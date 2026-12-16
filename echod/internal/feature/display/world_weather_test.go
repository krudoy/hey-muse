//go:build !dot

package display

import (
	"testing"
	"time"
)

// A kept place carries its coordinates for the weather; a zone alone, and coordinates that do not
// read, carry none and the row is the clock it always was.
func TestWorldPlacesCarryCoordinates(t *testing.T) {
	got := worldPlaces([]string{
		"Warsaw=Europe/Warsaw@52.2297,21.0122",
		"Pune=Asia/Kolkata",
		"Nowhere=Europe/Paris@north,2",
	})
	if len(got) != 3 {
		t.Fatalf("worldPlaces gave %d places, want 3", len(got))
	}
	if got[0].name != "Warsaw" || !got[0].placed || got[0].lat != 52.2297 || got[0].lon != 21.0122 {
		t.Errorf("Warsaw = %+v, want its name and coordinates", got[0])
	}
	if got[1].name != "Pune" || got[1].placed {
		t.Errorf("Pune = %+v, want no coordinates", got[1])
	}
	if got[2].name != "Nowhere" || got[2].placed {
		t.Errorf("Nowhere = %+v, want the place kept and the coordinates left off", got[2])
	}
	if sky := worldSky(got[1], time.Now()); sky != "" {
		t.Errorf("a place with no coordinates has weather %q", sky)
	}
}

func TestDayAndSky(t *testing.T) {
	for _, c := range []struct{ day, sky, want string }{
		{"Tomorrow", "18° Rain", "Tomorrow · 18° Rain"},
		{"", "18° Rain", "18° Rain"},
		{"Tomorrow", "", "Tomorrow"},
		{"", "", ""},
	} {
		if got := dayAndSky(c.day, c.sky); got != c.want {
			t.Errorf("dayAndSky(%q, %q) = %q, want %q", c.day, c.sky, got, c.want)
		}
	}
}

// A reading is fetched when there is none, again when it is half an hour old, and never while a
// fetch is out or just after one was tried.
func TestSkyDue(t *testing.T) {
	now := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		r    worldReading
		want bool
	}{
		{"never read", worldReading{}, true},
		{"fresh", worldReading{fetched: now.Add(-time.Minute), tried: now.Add(-time.Minute)}, false},
		{"half an hour old", worldReading{fetched: now.Add(-31 * time.Minute), tried: now.Add(-31 * time.Minute)}, true},
		{"fetch out", worldReading{busy: true}, false},
		{"just tried and failed", worldReading{tried: now.Add(-time.Minute)}, false},
		{"failed a while ago", worldReading{tried: now.Add(-6 * time.Minute)}, true},
	} {
		if got := skyDue(&c.r, now); got != c.want {
			t.Errorf("%s: skyDue = %v, want %v", c.name, got, c.want)
		}
	}
}
