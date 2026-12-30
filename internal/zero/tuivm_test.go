package zero

import (
	"testing"
)

// The live screen offers the VM kind only when the server's overview says the
// MicroVM gateway answered (vm_available). It is asked through the API, not
// computed by the screen.
func TestHomeLoadTakesVMFromAPI(t *testing.T) {
	startTestAPI(t)
	msg, ok := homeLoadWith(testProbes()).(homeLoaded)
	if !ok {
		t.Fatal("no homeLoaded")
	}
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if want := msg.o.vmAvailable; msg.vmOK != want {
		t.Fatalf("vmOK %v, the answer says %v", msg.vmOK, want)
	}
}
