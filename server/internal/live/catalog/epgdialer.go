package catalog

import "context"

// The dialer of the EPG sources (concept 28 stage 2, E-28-25 (a); 09 2.1 and 3.2, 12 4.3 and 4.5,
// SM-01, SM-13): package live/epg fetches the XMLTV file of a source only through it, never with a
// client of its own. A url source has its own transport with a guard of its own fixed targets
// (live_net_targets.epg_source_id): public addresses are allowed, an address in the home network
// only inside these targets, never loopback or the server itself, checked at the address really
// dialled, after every redirect too. The targets of a live source never hold for an EPG source,
// and the targets of an EPG source never for anything else. An xtream source fetches xmltv.php of
// its input source with the credentials, the transport and the fixed targets of that live source.
// A change of the targets (or of the rules of the input source) ends a running fetch, while the
// body is read too, with codeInterrupted. The images of a file never use a target (SM-13): they go
// through the transport of no source.

// EPGFetch is one GET of the file of an EPG source.
type EPGFetch struct {
	// URL is the address of a url source, decrypted by package live/epg; it never reaches a log or
	// an error (netguard.Clean). FetchXtreamEPG builds its address itself and ignores it.
	URL string
	// ETag and LastModified make the fetch conditional (If-None-Match, If-Modified-Since); a 304
	// is Response.NotModified with no body.
	ETag, LastModified string
	// MaxBytes is the limit of the body as it comes (packed or not, 09 12); Accept-Encoding is
	// identity, so the bytes are the file as the source serves it.
	MaxBytes int64
}

// EPGDialer fetches the files of the EPG sources (package live/epg, stage 2 P5). Errors are
// *FetchError with a stable code: local_not_allowed for an address outside the targets (no
// connection was made), interrupted when the targets changed during the fetch, and the codes of
// Fetcher.Get otherwise.
type EPGDialer interface {
	// FetchEPG fetches r.URL for the stored url source epgSourceID with its own fixed targets.
	FetchEPG(ctx context.Context, epgSourceID int64, r EPGFetch) (*Response, error)
	// TestEPG fetches r.URL for testLiveEpgSource with the targets of plan, the checked and not
	// yet stored localTargets of the write (CheckEPGTargets), on a transport of its own.
	TestEPG(ctx context.Context, plan *EPGTargetPlan, r EPGFetch) (*Response, error)
	// FetchXtreamEPG fetches xmltv.php of the Xtream source inputSourceID (09 2.1) with its
	// credentials, its transport and its fixed targets; model.ErrNotFound for another source.
	FetchXtreamEPG(ctx context.Context, inputSourceID int64, r EPGFetch) (*Response, error)
}

// EPGTargetPlan is a checked list of the fixed targets of an EPG source (CheckEPGTargets): the
// whole new list against the stored one, with the confirmTokens of its new targets.
type EPGTargetPlan struct{}

// Owner is the owner of fixed targets: a live source or, with EPG, an EPG source (stage 2,
// E-28-25 (a)); ID 0 is a new one. A confirmToken is bound to its owner, so a target confirmed
// for one never holds for another, of either kind.
type Owner struct {
	EPG bool
	ID  int64
}
