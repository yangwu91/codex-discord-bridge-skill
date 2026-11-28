//go:build darwin || windows

package icons

import "embed"

// Status contains the original menu bar and notification area artwork.
//
//go:embed status/*-16.png status/*@2x.png
var Status embed.FS
