package api

import (
	"context"

	"github.com/slouchcat/slouchcat/server/internal/model"
)

// SessionEnds is the one dispatcher «end the sessions of this login, profile or account» (concept 32
// section 11.1): every place where playback ends calls it once instead of calling the library, the
// radio and live TV one by one. Each method keeps the order and the error handling those places
// had: the library first (it revokes the stream tokens and stops the HLS output), and the first
// error returns. A nil service is skipped. The server builds it from its Options (ends); main
// hands its Revoked method to auth and admin for the sessions they revoke outside the handlers.
type SessionEnds struct {
	Playback  PlaybackService
	Radio     RadioService
	Live      LiveService
	Recording RecordingService
}

// ends is the dispatcher of the server's services.
func (s *server) ends() SessionEnds {
	return SessionEnds{Playback: s.opts.Playback, Radio: s.opts.Radio, Live: s.opts.Live, Recording: s.opts.Recording}
}

// Login ends what a login session plays: a logout, a profile switch, a device signed out. radioBy is
// the reason the radio's listen sessions end with (model.StoppedByLogout, model.StoppedByRevoked).
func (e SessionEnds) Login(ctx context.Context, sessionID int64, radioBy string) error {
	if e.Playback != nil {
		if err := e.Playback.EndSession(ctx, sessionID); err != nil {
			return err
		}
	}
	// The listen sessions of the radio (concept 16, 3.7).
	if e.Radio != nil {
		if err := e.Radio.EndSession(ctx, sessionID, radioBy); err != nil {
			return err
		}
	}
	// The TV streams (concept 31 section 14).
	if e.Live != nil {
		e.Live.EndSession(ctx, sessionID)
	}
	// The playbacks of recordings (concept 32 section 11.1).
	if e.Recording != nil {
		e.Recording.EndLoginPlayback(ctx, sessionID)
	}
	return nil
}

// Revoked ends the TV streams and the playbacks of recordings of login sessions that auth or admin
// revoked outside the handlers that end streams (a password change, a demotion, a new app sign-in on
// the device, a forgotten device): the library's playback rows go with the sessions, and the radio
// checks its sessions per request.
func (e SessionEnds) Revoked(ctx context.Context, sessionIDs []int64) {
	for _, id := range sessionIDs {
		if e.Live != nil {
			e.Live.EndSession(ctx, id)
		}
		if e.Recording != nil {
			e.Recording.EndLoginPlayback(ctx, id)
		}
	}
}

// Account ends everything of an account before it is deleted: the playback, the playbacks and the
// running recordings (concept 32 sections 9.4 and 11.1), the TV streams (concept 31 section 14) and the radio's listen sessions
// (concept 16, 3.7). Nil when no service is set, so the deletion runs without a hook as before.
func (e SessionEnds) Account() func(context.Context, int64) error {
	if e.Playback == nil && e.Radio == nil && e.Live == nil && e.Recording == nil {
		return nil
	}
	return func(ctx context.Context, accountID int64) error {
		if e.Playback != nil {
			if err := e.Playback.EndAccount(ctx, accountID); err != nil {
				return err
			}
		}
		if e.Recording != nil {
			if err := e.Recording.EndAccount(ctx, accountID); err != nil {
				return err
			}
		}
		if e.Live != nil {
			e.Live.EndAccount(ctx, accountID)
		}
		if e.Radio != nil {
			return e.Radio.EndAccount(ctx, accountID)
		}
		return nil
	}
}

// Profile ends the playback of a profile that is about to be deleted, inside the deletion (before its
// rows go); nil without the library. The TV streams end after the deletion (DeletedProfile).
func (e SessionEnds) Profile() func(context.Context, int64) error {
	if e.Playback == nil {
		return nil
	}
	return e.Playback.EndProfile
}

// ProfileEnded is the library's hook OnProfileEnd (playback.Service): after the library ended the
// playback of a profile at its daily limit or before its deletion, the radio's listen sessions
// (concept 16, 3.7) of the profile end too, and at the daily limit its playbacks of recordings
// (concept 32 K32-S-07). A deleted profile's playbacks of recordings end in DeletedProfile, after
// its rows are gone, so they end once.
func (e SessionEnds) ProfileEnded(ctx context.Context, profileID int64, stoppedBy string) error {
	if e.Recording != nil && stoppedBy == model.StoppedByLimit {
		e.Recording.EndProfilePlayback(ctx, profileID)
	}
	if e.Radio != nil {
		return e.Radio.EndProfile(ctx, profileID, stoppedBy)
	}
	return nil
}

// DeletedProfile ends the TV streams (concept 31 section 14) and the playbacks of recordings
// (concept 32 section 11.1) of a deleted profile.
func (e SessionEnds) DeletedProfile(ctx context.Context, profileID int64) {
	if e.Live != nil {
		e.Live.EndProfile(ctx, profileID)
	}
	if e.Recording != nil {
		e.Recording.EndProfilePlayback(ctx, profileID)
	}
}

// TVAccount ends the TV streams and the playbacks of recordings of an account whose TV right was
// taken away (concept 31 section 14, concept 32 section 11.1). It only touches memory, so the callers
// run it before a recheck that may fail.
func (e SessionEnds) TVAccount(ctx context.Context, accountID int64) {
	if e.Live != nil {
		e.Live.EndAccount(ctx, accountID)
	}
	if e.Recording != nil {
		e.Recording.EndAccountPlayback(ctx, accountID)
	}
}

// TVProfile ends the TV streams and the playbacks of recordings of a profile whose TV right was
// switched off.
func (e SessionEnds) TVProfile(ctx context.Context, profileID int64) {
	if e.Live != nil {
		e.Live.EndProfile(ctx, profileID)
	}
	if e.Recording != nil {
		e.Recording.EndProfilePlayback(ctx, profileID)
	}
}
