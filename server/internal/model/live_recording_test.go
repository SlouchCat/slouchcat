package model

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// The shape of a create request (08 3.5): the fields of its kind, none of another kind, the
// ranges, a manual recording of at most 24 hours (Z-9).
func TestLiveRecordingCreateValidate(t *testing.T) {
	t.Parallel()
	start := time.Date(2030, 1, 2, 19, 0, 0, 0, time.UTC)
	n := func(v int) *int { return &v }
	for _, tc := range []struct {
		c    LiveRecordingCreate
		want string // the fields with their codes; empty = valid
	}{
		{LiveRecordingCreate{Kind: LiveRecordingInstant, ChannelID: 1}, ""},
		{LiveRecordingCreate{Kind: LiveRecordingInstant, ChannelID: 1, Until: LiveUntilStopped, PreMinutes: n(30), PostMinutes: n(60)}, ""},
		{LiveRecordingCreate{Kind: LiveRecordingSingle, ProgrammeRef: "1-2-0a1b2c3d", RetentionDays: n(14)}, ""},
		{LiveRecordingCreate{Kind: LiveRecordingManual, ChannelID: 2, Start: start, End: start.Add(24 * time.Hour), Name: "Alpha", RetentionDays: n(0)}, ""},
		{LiveRecordingCreate{Kind: "rule"}, "kind:invalid_value"},
		{LiveRecordingCreate{Kind: LiveRecordingInstant, Until: "minutes", Name: "x"}, "channelId:required until:invalid_value name:not_allowed"},
		{LiveRecordingCreate{Kind: LiveRecordingSingle, ChannelID: 1, Start: start}, "programmeRef:required channelId:not_allowed start:not_allowed"},
		{LiveRecordingCreate{Kind: LiveRecordingManual, ChannelID: 1, Start: start, End: start, Name: "x"}, "end:before_start"},
		{LiveRecordingCreate{Kind: LiveRecordingManual, ChannelID: 1, Start: start, End: start.Add(24*time.Hour + time.Minute), Name: "x"}, "end:too_long"},
		{LiveRecordingCreate{Kind: LiveRecordingManual, ChannelID: 1, Start: start, End: start.Add(time.Hour), ProgrammeRef: "r"}, "name:required programmeRef:not_allowed"},
		{LiveRecordingCreate{Kind: LiveRecordingInstant, ChannelID: 1, PreMinutes: n(31), PostMinutes: n(-1), RetentionDays: n(5)},
			"preMinutes:out_of_range postMinutes:out_of_range retentionDays:invalid_value"},
	} {
		err := tc.c.Validate()
		var got string
		var v *ValidationError
		if errors.As(err, &v) {
			for i, f := range v.Fields {
				if i > 0 {
					got += " "
				}
				got += fmt.Sprintf("%s:%s", f.Field, f.Code)
			}
		} else if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.c, got, tc.want)
		}
	}
}
