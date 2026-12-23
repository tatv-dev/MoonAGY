// Package plugin embeds the same Studio assets used by source installations.
package plugin

import "embed"

//go:embed plugin.json mcp_config.json rules sidecars skills
var Assets embed.FS
