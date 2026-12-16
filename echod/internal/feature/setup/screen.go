package setup

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/lib/openmeteo"
)

// The screen's own settings that a device far from its owner still needs set from a phone: how the
// clock looks, what a tap on it does, the slideshow, and weather art in place of its photos. On the
// Screen & Photos tab, over the dashboard and the photos; the rest of what the screen shows is still
// set on the screen, where it can be seen.

// ScreenChoices is the clock's look as the screen offers it, handed in by the display, which imports
// this package rather than the other way round. Choose saves one and tells Home Assistant.
type ScreenChoices struct {
	Styles  []string
	Current func() int
	Choose  func(int)

	// Taps are what a tap on the clock can do, where the screen offers the choice (the Show), with the
	// one chosen and how to choose one.
	Taps      []string
	TapNow    func() int
	ChooseTap func(int)

	// Places is how many of the World style's places the screen has room for.
	Places int

	// Swipe sets Swipe between clock styles, telling Home Assistant.
	Swipe func(bool)
}

// maxWorldPlaces is how many World places the page takes: the most any screen shows.
const maxWorldPlaces = 3

// fewerPlaces says so when this screen shows fewer World places than the page takes.
func fewerPlaces(n int) string {
	if n <= 0 || n >= maxWorldPlaces {
		return ""
	}
	return fmt.Sprintf(" This screen shows the first %d.", n)
}

var screen atomic.Pointer[ScreenChoices]

// SetScreen is how the display offers its choices; a device with no screen never calls it.
func SetScreen(s *ScreenChoices) { screen.Store(s) }

// slideshowModes are the slideshow's modes as the page names them, with what the config keeps.
var slideshowModes = []struct{ label, value string }{
	{"Off", ""},
	{"Behind the clock", config.SlideshowBackground},
	{"Screensaver, after a while", config.SlideshowScreensaver},
}

func screenSection(w http.ResponseWriter, token string) {
	s := screen.Load()
	if s == nil {
		return
	}
	fmt.Fprint(w, `<fieldset><legend>The screen</legend><form method="post" action="/setup/save">`)
	hidden(w, token, "screen", "photos")
	fmt.Fprint(w, `<label for="clockstyle">Clock style</label><select id="clockstyle" name="clockstyle">`)
	cur := s.Current()
	for i, l := range s.Styles {
		fmt.Fprintf(w, `<option value="%d"%s>%s</option>`, i, selected(i == cur), html.EscapeString(l))
	}
	fmt.Fprint(w, `</select>`)
	places := strings.Join(config.Get().Screen.WorldClocks, "\n")
	fmt.Fprintf(w, `<label for="world">World clock places</label>
	 <textarea id="world" name="world" rows="3" placeholder="Warsaw&#10;Mama: Pune&#10;Europe/London">%s</textarea>
	 <p class="note">For the World clock style: up to %d places, one on a line. A town is looked up when
	  you save, and its row then shows its weather too; give it a name of your own like Mama: Pune, and
	  add a country (Warsaw, Poland) when a name is not the town you meant. A time zone name like
	  Europe/London, or Pune=Asia/Kolkata, still works and shows no weather. Leave it empty for New
	  York, London and Tokyo.%s</p>`, html.EscapeString(places), maxWorldPlaces, fewerPlaces(s.Places))
	swipe := ""
	if !config.Get().Screen.NoStyleSwipe {
		swipe = " checked"
	}
	fmt.Fprintf(w, `<p><label><input type="checkbox" name="swipe" value="yes" style="width:auto"%s> Swipe between clock
	 styles: a swipe left or right across the clock turns to the next style or the one before</label></p>`, swipe)
	if len(s.Taps) > 0 {
		// Only where there is a Tap on the clock to set (the Show).
		fmt.Fprint(w, `<p class="note">Off whenever Tap on the clock is Nothing, too.</p>`)
	}
	if len(s.Taps) > 0 {
		fmt.Fprint(w, `<label for="clocktap">Tap on the clock</label><select id="clocktap" name="clocktap">`)
		now := s.TapNow()
		for i, l := range s.Taps {
			fmt.Fprintf(w, `<option value="%d"%s>%s</option>`, i, selected(i == now), html.EscapeString(l))
		}
		fmt.Fprint(w, `</select>`)
	}
	fmt.Fprint(w, `<label for="slideshow">Slideshow</label><select id="slideshow" name="slideshow">`)
	mode := home.Get().SlideshowMode()
	for _, m := range slideshowModes {
		fmt.Fprintf(w, `<option value="%s"%s>%s</option>`, m.value, selected(m.value == mode), m.label)
	}
	art := ""
	if home.Get().SlideshowArt() {
		art = " checked"
	}
	fmt.Fprintf(w, `</select>
	 <p><label><input type="checkbox" name="art" value="yes" style="width:auto"%s> Weather art in place of photos</label></p>
	 <p class="note">Weather art is a landscape the device draws for the weather and the time of day, with rain,
	  snow and clouds moving over it. It needs no photos and no Home Assistant.</p>
	 <p><button type="submit">Save</button></p></form></fieldset>`, art)
}

func saveScreen(r *http.Request) string {
	s := screen.Load()
	if s == nil {
		return "this device has no screen"
	}
	i, err := strconv.Atoi(r.PostFormValue("clockstyle"))
	if err != nil || i < 0 || i >= len(s.Styles) {
		return "that is not a clock style this device has"
	}
	mode := r.PostFormValue("slideshow")
	known := false
	for _, m := range slideshowModes {
		known = known || m.value == mode
	}
	if !known {
		return "that is not a slideshow this device has"
	}
	tap := -1
	if len(s.Taps) > 0 {
		t, err := strconv.Atoi(r.PostFormValue("clocktap"))
		if err != nil || t < 0 || t >= len(s.Taps) {
			return "that is not something a tap on the clock can do"
		}
		tap = t
	}
	world, has := r.PostForm["world"]
	var places []string
	if has {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		var problem string
		if places, problem = worldZones(ctx, strings.Join(world, "\n")); problem != "" {
			return problem
		}
	}
	if i != s.Current() {
		s.Choose(i)
	}
	if tap >= 0 && tap != s.TapNow() {
		s.ChooseTap(tap)
	}
	if on := r.PostFormValue("swipe") == "yes"; on == config.Get().Screen.NoStyleSwipe {
		if s.Swipe != nil {
			s.Swipe(on)
		} else if err := config.Set().Screen().NoStyleSwipe(!on); err != nil {
			return "the swipe setting could not be saved"
		}
	}
	if has && !slices.Equal(places, config.Get().Screen.WorldClocks) {
		if err := config.Set().Screen().WorldClocks(places); err != nil {
			return "the world clock places could not be saved"
		}
	}
	h := home.Get()
	h.ChooseSlideshowMode(mode)
	// The mode first, then the art: ticking weather art with the slideshow off turns it on behind the
	// clock (SetSlideshowArt), and choosing Off with the art already ticked turns the slideshow off.
	if on := r.PostFormValue("art") == "yes"; on != h.SlideshowArt() {
		h.SetSlideshowArt(on)
	}
	slog.Info("setup page: screen set", "clock style", strings.ToLower(s.Styles[i]), "slideshow", mode, "art", h.SlideshowArt())
	return ""
}

// findPlace looks a town up for worldZones; a variable so the tests can answer without a network.
var findPlace = openmeteo.Find

// bareZones are the time zone names with no slash that nobody means as a town.
var bareZones = map[string]bool{
	"UTC": true, "Local": true, "GMT": true, "Factory": true,
	"EST": true, "MST": true, "HST": true,
	"EST5EDT": true, "CST6CDT": true, "MST7MDT": true, "PST8PDT": true,
}

// worldZones is the World style's places as typed, one on a line, checked and put in the form the
// config keeps. A line is a town ("Warsaw", or "Warsaw, Poland" to say which one), a name of your own
// and a town ("Mama: Pune"), a time zone name ("Europe/London"), or a name and a zone
// ("Pune=Asia/Kolkata"). A town is looked up now and kept with its zone and coordinates
// ("Warsaw=Europe/Warsaw@52.2297,21.0122"), which is what its weather is fetched for; a zone alone
// has no coordinates and shows no weather. A line already in the kept form is taken as it stands, so
// saving the page again looks nothing up. The old comma-separated list of zones on one line is still
// read as the places it was. There can be at most maxWorldPlaces; none is the style's own places.
func worldZones(ctx context.Context, typed string) ([]string, string) {
	var lines []string
	for _, line := range strings.Split(typed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// The places used to be typed comma-separated on one line. That still reads as places when
		// every part is a zone or a name and a zone; a town with its country ("Warsaw, Poland") has a
		// part that is neither, and stays one line to look up.
		if parts := strings.Split(line, ","); len(parts) > 1 && allZoneParts(parts) {
			lines = append(lines, parts...)
		} else {
			lines = append(lines, line)
		}
	}
	var out []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		place, problem := worldPlace(ctx, strings.TrimSpace(line))
		if problem != "" {
			return nil, problem
		}
		out = append(out, place)
	}
	if len(out) > maxWorldPlaces {
		return nil, fmt.Sprintf("the World clock has room for %d places at most", maxWorldPlaces)
	}
	return out, ""
}

func allZoneParts(parts []string) bool {
	for _, part := range parts {
		if !zonePart(part) {
			return false
		}
	}
	return true
}

// zonePart is whether one comma-separated part is a zone, or a name and a zone, as the places were
// typed before they had a line each. Empty parts (a trailing comma) are let through and dropped later.
func zonePart(part string) bool {
	part = strings.TrimSpace(part)
	if part == "" {
		return true
	}
	if _, zone, aliased := strings.Cut(part, "="); aliased {
		part = zone
	}
	// Coordinates ride after an @, and the comma between them is not a place separator: a kept place
	// is never split here, because its last part ("21.0122") is no zone.
	part = strings.Join(strings.Fields(part), "_")
	if bareZones[part] {
		return true
	}
	_, err := time.LoadLocation(part)
	return err == nil
}

// worldPlace is one line of the World places, in the form the config keeps, or why it cannot be.
func worldPlace(ctx context.Context, line string) (string, string) {
	if line == "" {
		return "", "a World clock place is empty"
	}
	// Already kept, coordinates and all: taken as it stands once checked, never looked up again.
	if head, coords, kept := strings.Cut(line, "@"); kept {
		label, zone, aliased := strings.Cut(head, "=")
		if !aliased {
			label, zone = "", head
		}
		label, zone = strings.TrimSpace(label), strings.Join(strings.Fields(zone), "_")
		lat, lon, ok := parseCoords(coords)
		if !ok {
			return "", fmt.Sprintf("%q does not end in coordinates like @52.2297,21.0122", line)
		}
		if problem := checkZone(line, label, zone, aliased); problem != "" {
			return "", problem
		}
		if label == "" {
			label = zoneCity(zone)
		}
		return fmt.Sprintf("%s=%s@%.4f,%.4f", label, zone, lat, lon), ""
	}
	// A name and a zone, as before: no coordinates, no weather.
	if label, zone, aliased := strings.Cut(line, "="); aliased {
		label, zone = strings.TrimSpace(label), strings.Join(strings.Fields(zone), "_")
		if problem := checkZone(line, label, zone, true); problem != "" {
			return "", problem
		}
		return label + "=" + zone, ""
	}
	// A zone on its own. A slash is what tells it from a town; the zones without one that are not
	// also towns (Singapore is both, and is taken for the town) are named here.
	if zone := strings.Join(strings.Fields(line), "_"); strings.Contains(zone, "/") || bareZones[zone] {
		if problem := checkZone(line, "", zone, false); problem != "" {
			return "", problem
		}
		return zone, ""
	}
	// A town, with a name of your own before a colon when there is one.
	label, town := "", line
	if name, rest, named := strings.Cut(line, ":"); named {
		label, town = strings.TrimSpace(name), strings.TrimSpace(rest)
		if label == "" || town == "" {
			return "", fmt.Sprintf("%q is not a name and a town; use a name like Mama: Pune", line)
		}
	}
	if strings.ContainsAny(label, "=@") {
		return "", fmt.Sprintf("the name in %q cannot hold = or @", line)
	}
	found, err := findPlace(ctx, town, "")
	if err != nil {
		return "", fmt.Sprintf("%q could not be looked up: %s", line, err)
	}
	if len(found) == 0 {
		return "", fmt.Sprintf("no place called %q was found; try a town and country, like Warsaw, Poland", town)
	}
	// The first match is the one kept, as for the device's own place; a country after the town is
	// how another of the same name is meant.
	p := found[0]
	if _, err := time.LoadLocation(p.Zone); err != nil || p.Zone == "" || p.Zone == "Local" {
		return "", fmt.Sprintf("%q was found, but its time zone (%q) is not one this device knows", line, p.Zone)
	}
	if label == "" {
		label, _, _ = strings.Cut(town, ",")
		label = strings.TrimSpace(label)
	}
	return fmt.Sprintf("%s=%s@%.4f,%.4f", label, p.Zone, p.Lat, p.Lon), ""
}

// checkZone is why a name and a zone cannot be kept, or "" when they can.
func checkZone(line, label, zone string, aliased bool) string {
	if aliased && label == "" {
		return fmt.Sprintf("%q has no name before its =; use a name like Pune=Asia/Kolkata", line)
	}
	if strings.ContainsAny(label, "=@") {
		return fmt.Sprintf("the name in %q cannot hold = or @", line)
	}
	if _, err := time.LoadLocation(zone); err != nil || zone == "Local" {
		return fmt.Sprintf("%q is not a time zone this device knows; use a name like America/Chicago or Europe/Paris, or a town like Warsaw", zone)
	}
	return ""
}

// parseCoords is "@52.2297,21.0122" without its @: a latitude and a longitude.
func parseCoords(s string) (lat, lon float64, ok bool) {
	a, b, cut := strings.Cut(strings.TrimSpace(s), ",")
	if !cut {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

// zoneCity is a zone said as a place, for a kept place that lost its name: "Europe/Warsaw" is "Warsaw".
func zoneCity(zone string) string {
	if i := strings.LastIndexByte(zone, '/'); i >= 0 {
		zone = zone[i+1:]
	}
	return strings.ReplaceAll(zone, "_", " ")
}
