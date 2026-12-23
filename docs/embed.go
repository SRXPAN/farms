// Package docs embeds the operator guide linked from Workbench.
package docs

import _ "embed"

//go:embed NEW_PHONE_RUNBOOK.md
var PhoneRunbook []byte
