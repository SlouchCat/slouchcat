// Package catalog is the catalogue of live TV (concept 28 stage 1a, step 1.7 and the server part
// of 1.9): the sources of the administrator with their encrypted values, fixed origins and rule
// version, the import of M3U/M3U8 lists and Xtream live categories and streams with size limits and
// detection by content, the stable identity of channels (07 7.1, RD-02), one write transaction per
// source and run (RD-03), the locks of hand changes (07 7.2), the job types livetv.sources.refresh
// and livetv.logo.fetch, the settings in live_config and the administration of channels.
//
// Secrets (T-28, 12 5.1): every address, credential and header value is stored with
// secrets.Keyring.EncryptBound, bound to its row; only site (scheme, host, port) and header names
// stand in clear. Values are decrypted only in memory, right before a fetch or for the receivers of
// package live (Targets); no value this package returns to the API carries one, and nothing here
// logs an address other than its site.
//
// Removing a source or changing its address, credentials, headers or origins ends its receivers
// (T-29, 07 10.3): after the commit the service tells the listeners of OnSourceChange, which package
// live subscribes. Disabling a channel ends nothing (OnChannelChange only informs).
//
// The package writes only below <cache>/live (uploads, the fetched lists, previews and logos); it
// never writes in a media folder and fetches with GET only (sandboxguard: inside).
package catalog
