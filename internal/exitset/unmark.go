package exitset

import "strings"

// marks are the control bytes testing writes under -v=test2json: 0x16 opens each
// of its own lines, also behind a line a test left unfinished, and 0x0F opens an
// error report. The replacer tries its pairs in order, so a marker that already
// starts a line does not leave an empty one.
var marks = strings.NewReplacer("\n\x16", "\n", "\x16", "\n", "\x0f", "")

// Unmark takes those bytes out of a test's output. Every reader of it must: left
// in, no `--- FAIL:`, package end or assertion is seen at its line start.
func Unmark(out string) string { return marks.Replace(out) }
