// Package contain is the contained launcher of live ffmpeg (concept 28, architecture T-27 and
// 10.8, security 6.3 and 6.5): a subcommand of the server binary, `slouchcat sandbox-exec`, that
// sets up the process and then replaces itself with ffmpeg through execve, so ffmpeg never runs a
// single instruction without its limits.
//
// In this order, all on one OS thread that is locked first and never released (rule 2 of 10.8:
// otherwise the Go scheduler could move the goroutine to a thread without the restrictions and
// ffmpeg would start unrestricted, which the measurement V-4 showed):
//
//  1. a small environment: PATH, LANG, TZ and the hardware variables (HardwareEnv, the same list
//     package transcode keeps for every ffmpeg), no SLOUCHCAT_*, no HOME and no proxy variable;
//  2. resource limits: no core files, 256 open files, RLIMIT_FSIZE 0 (ffmpeg writes no file),
//     optionally an address space limit; never RLIMIT_NPROC (RT-16);
//  3. PR_SET_NO_NEW_PRIVS;
//  4. PR_SET_PDEATHSIG SIGKILL, then a check that the parent is still the server;
//  5. Landlock, hard: every right the running kernel knows is handled; read only system paths,
//     the own /proc entry and the given inputs, execute only ffmpeg and its ELF interpreter, write
//     only /dev/null, /dev/dri and the NVIDIA devices, no file anywhere (the live segments come
//     from stdout), TCP connect only to one given port (profile forwarder) or none (profile
//     transcode);
//  6. a seccomp allow list: architecture check, x32 and 32-bit calls killed, no socket at all in
//     the profile transcode, no io_uring, clone without namespace flags, clone3 and memfd_create
//     answer ENOSYS, resource, scheduling and priority calls only on the own process (EPERM
//     otherwise), tgkill only into the own thread group, prctl only with a list of options,
//     everything else kills the process;
//  7. a self check on the same thread (/proc/thread-self/status shows NoNewPrivs 1 and Seccomp 2,
//     the deny probe such as /config/secret.key fails with EACCES);
//  8. every descriptor from 3 up marked close-on-exec (close_range), so ffmpeg gets only stdin,
//     stdout and stderr;
//  9. execve of ffmpeg.
//
// What the containment does not limit is which code runs. The execute right of Landlock is no
// boundary for code: the ELF interpreter must be executable for the kernel to start ffmpeg, and it
// runs any readable ELF file as a program (ld-linux-x86-64.so.2 /usr/bin/<any>); code that has
// taken over ffmpeg can make memory executable anyway. Whatever runs that way carries the same
// limits: Landlock, seccomp and no_new_privs pass on across execve and cannot be lifted.
// memfd_create answers ENOSYS and execveat is not allowed, so no executable file outside the read
// paths comes about. The boundary is what the process can reach (files, network, signals, other
// processes), security 6.3 «Grenzen der Hülle».
//
// Any failure aborts with exit code ExitAbort and one line "sandbox-exec: abort part=<part>:
// <detail>" on stderr; ffmpeg does not start. There is no best-effort mode and no switch to start
// ffmpeg without the containment (E-28-04 (b)). Only linux/amd64 can contain ffmpeg; on every
// other platform Check reports "not available" and Run aborts with part platform.
//
// The server uses Command to wrap a live ffmpeg argument list into a launcher call and Check (once
// at start) to learn whether containment is available, and why not. The subcommand is dispatched
// as the first statement of main in cmd/slouchcat, before any configuration is loaded; the
// launcher never reads secret.key, it only checks that it cannot open it.
package contain
