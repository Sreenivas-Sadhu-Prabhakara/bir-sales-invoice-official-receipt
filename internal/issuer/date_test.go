package issuer

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	got, err := ParseDate("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if got != NewDate(2026, time.January, 31) {
		t.Fatalf("ParseDate gave %s", got)
	}
	empty, err := ParseDate("  ")
	if err != nil || !empty.Zero() {
		t.Fatalf("an empty string should be the zero date, got %s %v", empty, err)
	}
	for _, in := range []string{"31-01-2026", "2026-02-30", "2026-13-01", "today"} {
		if _, err := ParseDate(in); err == nil {
			t.Errorf("ParseDate(%q) should have failed", in)
		}
	}
}

func TestDateValid(t *testing.T) {
	if NewDate(2024, time.February, 29).Valid() == false {
		t.Error("2024 is a leap year")
	}
	if NewDate(2026, time.February, 29).Valid() {
		t.Error("2026 is not a leap year")
	}
	if NewDate(1800, time.January, 1).Valid() {
		t.Error("1800 is outside the range this tool works with")
	}
	if (Date{}).Valid() {
		t.Error("the zero date is not valid")
	}
}

func TestDateOrdering(t *testing.T) {
	early := MustParseDate("2026-01-05")
	late := MustParseDate("2026-03-01")
	if !early.Before(late) || !late.After(early) || early.Equal(late) {
		t.Fatal("ordering is wrong")
	}
	if !early.Equal(MustParseDate("2026-01-05")) {
		t.Fatal("the same day should compare equal")
	}
	if !late.Within(early, MustParseDate("2026-12-31")) {
		t.Fatal("a date inside the window should be within it")
	}
	if early.Within(late, Date{}) {
		t.Fatal("a date before an open-ended window should be outside it")
	}
	if !late.Within(Date{}, Date{}) {
		t.Fatal("a window open at both ends holds every date")
	}
}

func TestQuarterAndYearMonth(t *testing.T) {
	cases := map[string]int{"2026-01-31": 1, "2026-03-31": 1, "2026-04-01": 2, "2026-09-30": 3, "2026-12-01": 4}
	for raw, want := range cases {
		if got := MustParseDate(raw).Quarter(); got != want {
			t.Errorf("%s is in quarter %d, want %d", raw, got, want)
		}
	}
	if got := MustParseDate("2026-07-04").YearMonth(); got != "2026-07" {
		t.Errorf("YearMonth = %q", got)
	}
}

func TestDateJSON(t *testing.T) {
	type holder struct {
		On Date `json:"on"`
	}
	raw, err := json.Marshal(holder{On: MustParseDate("2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"on":"2026-01-31"}` {
		t.Fatalf("marshalled to %s", raw)
	}
	var back holder
	if err := json.Unmarshal([]byte(`{"on":null}`), &back); err != nil {
		t.Fatal(err)
	}
	if !back.On.Zero() {
		t.Fatalf("null should read as the zero date, got %s", back.On)
	}
	if err := json.Unmarshal([]byte(`{"on":"2026-02-30"}`), &back); err == nil {
		t.Fatal("an impossible date should be refused on the way in")
	}
	if got, err := json.Marshal(holder{}); err != nil || string(got) != `{"on":null}` {
		t.Fatalf("the zero date marshalled to %s, %v", got, err)
	}
}
