package model

import (
	"errors"
	"fmt"
	"testing"
)

// fieldCodes renders the fields of a *ValidationError as "field:code" in their order.
func fieldCodes(err error) string {
	var v *ValidationError
	if !errors.As(err, &v) {
		if err != nil {
			return err.Error()
		}
		return ""
	}
	var out string
	for i, f := range v.Fields {
		if i > 0 {
			out += " "
		}
		out += fmt.Sprintf("%s:%s", f.Field, f.Code)
	}
	return out
}

// The shape of a rule (08 3.6): the fields of its kind and none of the other, no name of a series
// (AK-L-178, m-7), a window with both ends and not equal (m-6), the ranges.
func TestLiveRuleCreateValidate(t *testing.T) {
	t.Parallel()
	n := func(v int) *int { return &v }
	const ref = "1-1893456000000-0a1b2c3d"
	for _, tc := range []struct {
		c    LiveRuleCreate
		want string // the fields with their codes; empty = valid
	}{
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref}, ""},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, AllChannels: true, MatchOnscreen: true, Weekdays: []int{6, 7},
			WindowFrom: "22:00", WindowTo: "01:30", FirstRunOnly: true, KeepLast: n(50), RetentionDays: n(30)}, ""},
		{LiveRuleCreate{Kind: LiveRuleRecurring, ChannelID: 3, Weekdays: []int{1, 2, 3, 4, 5}, StartLocal: "19:30", DurationMinutes: 25,
			Name: "Testkanal 1, Mo–Fr 19:30", PreMinutes: n(0), PostMinutes: n(60)}, ""},
		{LiveRuleCreate{Kind: "keyword"}, "kind:invalid_value"},
		{LiveRuleCreate{Kind: LiveRuleSeries, Name: "Testserie Beta", ChannelID: 1, StartLocal: "20:00", DurationMinutes: 60},
			"programmeRef:required channelId:not_allowed startLocal:not_allowed durationMinutes:not_allowed name:not_allowed"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, WindowFrom: "20:00"}, "windowTo:required"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, WindowTo: "20:00"}, "windowFrom:required"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, WindowFrom: "20:00", WindowTo: "20:00"}, "windowTo:invalid_value"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, WindowFrom: "24:00", WindowTo: "20:00"}, "windowFrom:invalid_value"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, Weekdays: []int{1, 1}}, "weekdays:invalid_value"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, Weekdays: []int{0}, KeepLast: n(0)}, "weekdays:invalid_value keepLast:out_of_range"},
		{LiveRuleCreate{Kind: LiveRuleRecurring}, "channelId:required weekdays:required startLocal:required durationMinutes:required name:required"},
		{LiveRuleCreate{Kind: LiveRuleRecurring, ChannelID: 1, Weekdays: []int{8}, StartLocal: "7:30", DurationMinutes: 721, Name: "x"},
			"weekdays:invalid_value startLocal:invalid_value durationMinutes:out_of_range"},
		{LiveRuleCreate{Kind: LiveRuleRecurring, ChannelID: 1, Weekdays: []int{1}, StartLocal: "07:30", DurationMinutes: 30, Name: "x",
			ProgrammeRef: ref, AllChannels: true, MatchOnscreen: true, MatchSubtitle: true, WindowFrom: "20:00", WindowTo: "21:00",
			FirstRunOnly: true},
			"programmeRef:not_allowed allChannels:not_allowed matchOnscreen:not_allowed matchSubtitle:not_allowed windowFrom:not_allowed " +
				"windowTo:not_allowed firstRunOnly:not_allowed"},
		{LiveRuleCreate{Kind: LiveRuleSeries, ProgrammeRef: ref, PreMinutes: n(31), PostMinutes: n(-1), RetentionDays: n(5), KeepLast: n(51)},
			"preMinutes:out_of_range postMinutes:out_of_range retentionDays:invalid_value keepLast:out_of_range"},
	} {
		if got := fieldCodes(tc.c.Validate()); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.c, got, tc.want)
		}
	}
}

// A change keeps kind and programme (Z-18), takes only the fields of the rule's kind, removes the
// window with two empty ends, takes every day for a series and keepLast 0 as «all».
func TestLiveRuleUpdateValidate(t *testing.T) {
	t.Parallel()
	n := func(v int) *int { return &v }
	str := func(v string) *string { return &v }
	yes := func() *bool { b := true; return &b }
	days := func(d ...int) *[]int { return &d }
	id := int64(4)
	for _, tc := range []struct {
		kind string
		u    LiveRuleUpdate
		want string
	}{
		{LiveRuleSeries, LiveRuleUpdate{}, ""},
		{LiveRuleSeries, LiveRuleUpdate{AllChannels: yes(), Weekdays: days(), WindowFrom: str(""), WindowTo: str(""), KeepLast: n(0),
			RetentionDays: n(0), MatchSubtitle: yes()}, ""},
		{LiveRuleSeries, LiveRuleUpdate{WindowFrom: str("23:00"), WindowTo: str("02:00"), FirstRunOnly: yes()}, ""},
		{LiveRuleRecurring, LiveRuleUpdate{Name: str("Neu"), ChannelID: &id, Weekdays: days(7), StartLocal: str("06:00"),
			DurationMinutes: n(720)}, ""},
		{LiveRuleSeries, LiveRuleUpdate{Kind: LiveRuleRecurring, ProgrammeRef: "1-2-0a1b2c3d"}, "kind:not_allowed programmeRef:not_allowed"},
		{LiveRuleSeries, LiveRuleUpdate{Name: str("Testserie Beta"), ChannelID: &id, StartLocal: str("20:00"), DurationMinutes: n(5)},
			"name:not_allowed channelId:not_allowed startLocal:not_allowed durationMinutes:not_allowed"},
		{LiveRuleSeries, LiveRuleUpdate{WindowFrom: str("20:00")}, "windowTo:required"},
		{LiveRuleSeries, LiveRuleUpdate{WindowFrom: str("20:00"), WindowTo: str("20:00")}, "windowTo:invalid_value"},
		{LiveRuleRecurring, LiveRuleUpdate{Name: str(""), Weekdays: days(), StartLocal: str("25:00"), DurationMinutes: n(0)},
			"name:required weekdays:required startLocal:invalid_value durationMinutes:out_of_range"},
		{LiveRuleRecurring, LiveRuleUpdate{AllChannels: yes(), MatchOnscreen: yes(), WindowFrom: str("20:00"), FirstRunOnly: yes()},
			"allChannels:not_allowed matchOnscreen:not_allowed windowFrom:not_allowed firstRunOnly:not_allowed"},
		{LiveRuleRecurring, LiveRuleUpdate{Weekdays: days(2, 2), PreMinutes: n(-1), RetentionDays: n(8), KeepLast: n(51)},
			"weekdays:invalid_value preMinutes:out_of_range retentionDays:invalid_value keepLast:out_of_range"},
	} {
		if got := fieldCodes(tc.u.Validate(tc.kind)); got != tc.want {
			t.Errorf("%s %+v: %q, want %q", tc.kind, tc.u, got, tc.want)
		}
	}
	if got := fieldCodes((LiveRuleQuery{Kind: "keyword"}).Validate()); got != "kind:invalid_value" {
		t.Errorf("query kind keyword: %q", got)
	}
	if err := (LiveRuleQuery{Kind: LiveRuleRecurring}).Validate(); err != nil {
		t.Errorf("query kind recurring: %v", err)
	}
}
