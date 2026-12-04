package defaults

import "embed"

// Files contains the common defaults available by topic.
//
//go:embed */common.json
var Files embed.FS
