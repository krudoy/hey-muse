//go:build !dot

package display

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
	"github.com/HuskerMinion/techo5/echod/internal/lib/openmeteo"
)

// The World style's weather: Open-Meteo at each place the setup page looked up by town, whose
// coordinates the config keeps (clock_style.go). A frame never waits on the network: it shows the
// last reading, and a place whose reading is due is fetched behind it. Temperatures follow the
// setup page's Temperatures setting, as the device's own weather does.

const (
	// worldSkyEvery is how old a place's reading may be before it is fetched again.
	worldSkyEvery = 30 * time.Minute
	// worldSkyStale is how old a reading may be and still be shown, as the device's own weather
	// reckons it (home/own_weather.go).
	worldSkyStale = 3 * time.Hour
	// worldSkyRetry is the soonest a place is asked again after a fetch, answered or not, so a
	// network that is down is not asked every second the clock draws.
	worldSkyRetry = 5 * time.Minute
)

// worldReading is one place's weather as last fetched.
type worldReading struct {
	temp    float64
	cond    string
	fetched time.Time // when it was read; zero until a fetch has answered
	tried   time.Time // when a fetch was last started
	busy    bool      // a fetch is out
}

var worldSkyCache struct {
	mu   sync.Mutex
	byAt map[string]*worldReading
}

// worldSky is a place's weather in words ("18° Rain") for its row, or "" when there is no reading
// worth showing yet. It starts a fetch when one is due and never waits for it.
func worldSky(p worldPlace, now time.Time) string {
	if !p.placed {
		return ""
	}
	fahrenheit := config.Get().Home.Fahrenheit()
	key := fmt.Sprintf("%.4f,%.4f,%t", p.lat, p.lon, fahrenheit)
	worldSkyCache.mu.Lock()
	if worldSkyCache.byAt == nil {
		worldSkyCache.byAt = map[string]*worldReading{}
	}
	r := worldSkyCache.byAt[key]
	if r == nil {
		r = &worldReading{}
		worldSkyCache.byAt[key] = r
	}
	if skyDue(r, now) {
		r.busy, r.tried = true, now
		go fetchWorldSky(key, p.lat, p.lon, fahrenheit)
	}
	sky := ""
	if !r.fetched.IsZero() && now.Sub(r.fetched) <= worldSkyStale {
		sky = skyWords(r.temp, r.cond)
	}
	worldSkyCache.mu.Unlock()
	return sky
}

// skyDue is whether a place is to be fetched now: nothing out, not just tried, and either never
// read or read long enough ago.
func skyDue(r *worldReading, now time.Time) bool {
	if r.busy || (!r.tried.IsZero() && now.Sub(r.tried) < worldSkyRetry) {
		return false
	}
	return r.fetched.IsZero() || now.Sub(r.fetched) >= worldSkyEvery
}

func fetchWorldSky(key string, lat, lon float64, fahrenheit bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	now, _, err := openmeteo.Forecast(ctx, lat, lon, fahrenheit, 1)
	worldSkyCache.mu.Lock()
	defer worldSkyCache.mu.Unlock()
	r := worldSkyCache.byAt[key]
	if r == nil {
		return
	}
	r.busy = false
	if err != nil {
		slog.Warn("screen: a world clock's weather", "place", key, "err", err)
		return
	}
	r.temp, r.cond, r.fetched = now.Temp, now.Condition, time.Now()
}

// skyWords is a reading as a row says it: the temperature rounded, as the clock's own weather is,
// and the condition in the screen's language. The temperature first, so a row too narrow for both
// loses the word and keeps the number.
func skyWords(temp float64, cond string) string {
	// Adding zero turns the -0 that rounding -0.4 gives into 0, as own_weather.go has it.
	return fmt.Sprintf("%.0f° %s", math.Round(temp)+0, locale.Sky(cond, screenLang()))
}

// parseCoords is the coordinates a kept place ends in, without their @: "52.2297,21.0122".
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
