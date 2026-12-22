//go:build windows

package fix

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestM5WindowsMetadataNormalizesOnlyAutoInheritedMarker(t *testing.T) {
	canonical := func(sddl string) string {
		t.Helper()
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Fatal(err)
		}
		value, err := metadataSD(sd)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	legacy := canonical("O:BAG:BAD:(A;ID;FA;;;SY)(A;ID;FA;;;BA)")
	if got := canonical("O:BAG:BAD:AI(A;ID;FA;;;SY)(A;ID;FA;;;BA)"); got != legacy {
		t.Fatal("bookkeeping marker changed comparable metadata")
	}
	for _, changed := range []string{
		"O:SYG:BAD:(A;ID;FA;;;SY)(A;ID;FA;;;BA)",
		"O:BAG:SYD:(A;ID;FA;;;SY)(A;ID;FA;;;BA)",
		"O:BAG:BAD:P(A;ID;FA;;;SY)(A;ID;FA;;;BA)",
		"O:BAG:BAD:AR(A;ID;FA;;;SY)(A;ID;FA;;;BA)",
		"O:BAG:BAD:(A;;FA;;;SY)(A;ID;FA;;;BA)",
		"O:BAG:BAD:(A;ID;FR;;;SY)(A;ID;FA;;;BA)",
		"O:BAG:BAD:(A;ID;FA;;;SY)",
	} {
		if canonical(changed) == legacy {
			t.Fatalf("permission metadata change was hidden: %s", changed)
		}
	}
}
