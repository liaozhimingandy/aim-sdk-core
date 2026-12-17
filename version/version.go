// Package version owns the single AIM product version.
//
// There is exactly one definition: Base. Every product surface (Go SDK,
// Server, WASM, native bindings, npm/SPM/Gradle metadata) reports this value,
// so a release never ships two different version numbers.
package version

import (
	_ "embed"
	"strings"
)

// Base is the global AIM version. Changing a release means changing this
// constant and the mirrored `version/version` file together; a unit test
// enforces that both stay identical.
const Base = "26.12.1-beta"

//go:embed version
var embedded string

// Version is the runtime version reported by the SDK, the Server and logs.
var Version = normalize(embedded)

func normalize(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.TrimPrefix(v, "v")
	if v == "" {
		v = Base
	}
	return "v" + v
}

// String returns the version without the optional leading "v".
func String() string {
	return strings.TrimPrefix(Version, "v")
}

