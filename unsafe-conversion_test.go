//go:build unsafe

package extnetip

import "testing"

func TestCheckLayout(t *testing.T) {
	t.Parallel()
	if err := checkLayout(); err != nil {
		t.Fatal(err)
	}
}
