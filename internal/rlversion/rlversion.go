// Package rlversion reads the version Rocket League was built as out of the
// installed game, so LobbyIQ can present itself to PsyNet as the same version.
//
// PsyNet rejects a sign-in whose version does not match the live client with
// "VersionMismatch", and Rocket League is patched every few weeks. The version
// compiled into dank/rlapi is therefore right only until the next patch, which
// would mean shipping a new LobbyIQ build for every one of them - or asking
// people to type a version string into their config, which they have no way of
// knowing. The game itself knows, and it is already on the machine.
//
// Nothing here touches the running game: it reads bytes out of an executable
// file on disk, which is no different from any other file read and is nothing
// anti-cheat has an opinion about.
package rlversion

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/ShakedShitrit/lobby-iq/internal/rlsetup"
)

// Version is how a Rocket League client identifies itself to PsyNet.
type Version struct {
	// Game is the build string, e.g. "260825.79374.526531". It changes with
	// every patch.
	Game string
	// FeatureSet is the protocol level, e.g. "PrimeUpdate59_1". It changes only
	// with a numbered update. Empty means it could not be read, and the caller
	// should keep whatever it was already using.
	FeatureSet string
}

func (v Version) String() string {
	if v.FeatureSet == "" {
		return v.Game
	}
	return fmt.Sprintf("%s (%s)", v.Game, v.FeatureSet)
}

// stamp identifies the file a cached result came from. Rocket League can be
// patched while LobbyIQ is running - the launcher updates it whenever the game
// is closed - and the next reconnect after that needs the new version, so a
// result is only reused while the file it was read from is unchanged.
type stamp struct {
	path string
	size int64
	mod  int64
}

var (
	mu     sync.Mutex
	cached Version
	from   []stamp
)

// Detect returns the version of the installed game. The boolean reports
// whether it could be read at all; false means the caller should carry on with
// whatever version it already has, which is the best guess available.
//
// Every installation is read - Epic and Steam can both be present - and the
// newest build wins, because after a patch one store's copy is routinely still
// the old one while the live servers already want the new one.
//
// The result is cached, so this is cheap enough to call on every connection.
// Only each file's size and timestamp are checked on a repeat call - a patched
// game changes both.
func Detect() (Version, bool) {
	var stamps []stamp
	for _, install := range rlsetup.FindAllRocketLeague() {
		path := install.ExePath()
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		stamps = append(stamps, stamp{path: path, size: info.Size(), mod: info.ModTime().UnixNano()})
	}
	if len(stamps) == 0 {
		return Version{}, false
	}

	mu.Lock()
	defer mu.Unlock()
	if cached.Game != "" && sameStamps(stamps, from) {
		return cached, true
	}

	var best Version
	for _, st := range stamps {
		v, found, err := scanFile(st.path)
		if err != nil || !found {
			continue
		}
		if best.Game == "" || newer(v, best) {
			best = v
		}
	}
	if best.Game == "" {
		return Version{}, false
	}
	cached, from = best, stamps
	return best, true
}

func sameStamps(a, b []stamp) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// newer reports whether a is a later build than b. Build strings look like
// "261215.33795.537503": a date, then two counters, the last being the
// changelist, which only ever grows.
func newer(a, b Version) bool {
	pa, pb := strings.Split(a.Game, "."), strings.Split(b.Game, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func scanFile(path string) (Version, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return Version{}, false, err
	}
	defer f.Close()
	return scan(f)
}
