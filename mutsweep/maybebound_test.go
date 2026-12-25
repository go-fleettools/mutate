package main

import "testing"

// mutate#119, R3. A guard kept in the head with conditions inserted into it is not
// proved to still refuse by a sweep that holds those conditions: the sweep shows
// they are tested, not that they lead to the base's refusal. A decoy beside the
// kept guard (an allow, a print, an unrelated refusal) is held just as well. A
// changed returned value is a changed refusal: it asks for its trailer.
const (
	mbBase = "package g\n\nimport \"errors\"\n\nfunc F(a, c int, verbose bool) error {\n\tif a < 0 {\n\t\treturn errors.New(\"a\")\n\t}\n\treturn nil\n}\n"
	// The kept guard holds only an ALLOW; an unrelated refusal follows it.
	mbAllow = "package g\n\nimport \"errors\"\n\nfunc F(a, c int, verbose bool) error {\n\tif a < 0 {\n\t\tif verbose {\n\t\t\treturn nil\n\t\t}\n\t}\n\tif c < 0 {\n\t\treturn errors.New(\"c\")\n\t}\n\treturn nil\n}\n"
	// The kept guard holds a print and no return at all.
	mbPrint = "package g\n\nimport \"errors\"\n\nfunc F(a, c int, verbose bool) error {\n\tif a < 0 {\n\t\tif verbose {\n\t\t\tprintln(\"a\")\n\t\t}\n\t}\n\tif c < 0 {\n\t\treturn errors.New(\"c\")\n\t}\n\treturn nil\n}\n"
)

func TestAKeptGuardHoldingAnAllowBesideAnUnrelatedRefusalIsReportedLost(t *testing.T) {
	for name, head := range map[string]string{"an allow": mbAllow, "a print, no return": mbPrint} {
		for lines, ls := range map[string][]int{"6 7 11": {6, 7, 11}, "6 11": {6, 11}, "a full sweep": nil} {
			t.Run(name+"/"+lines, func(t *testing.T) {
				work := beRepo(t, mbBase, head)
				beSweep(t, head, ls)
				if got := beOpen(judged(t, work)); len(got) == 0 {
					t.Error("accepted: the refusal on a < 0 is gone")
				}
			})
		}
	}
}
