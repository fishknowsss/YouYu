// SPDX-License-Identifier: GPL-3.0-only
package text

import _ "embed"

// Inter Variable 4.1, SIL OFL 1.1. See resources/THIRD-PARTY-NOTICES.txt.
// The image section is read on demand. No startup decoding or heap copy.
//
//go:embed inter-1x.bin
var interSource string

func init() { interMasks = interSource }
