package app

import (
	"testing"

	"github.com/egoist/mygo"
)

// 在程序坞中显示 off ("menubar") keeps the Dock icon away, a window open or
// not, and the icon in the menu bar; on, the Dock shows.
func TestMenuBarAloneKeepsDockHidden(t *testing.T) {
	s := settings{AppIcon: "menubar"}
	if !showsTray(s) {
		t.Fatal("the menu bar alone must keep its icon")
	}
	if got := activationPolicy(s, true); got != mygo.ActivationPolicyAccessory {
		t.Errorf("menubar: policy = %v, want accessory", got)
	}
	for _, icon := range []string{"dock-and-menubar", "dock", ""} {
		if got := activationPolicy(settings{AppIcon: icon}, true); got != mygo.ActivationPolicyRegular {
			t.Errorf("%q: policy = %v, want regular", icon, got)
		}
	}
}

// Without the menu bar's icon, the Dock is the only way back in.
func TestMenuBarAloneKeepsDockWithoutTray(t *testing.T) {
	if got := activationPolicy(settings{AppIcon: "menubar"}, false); got != mygo.ActivationPolicyRegular {
		t.Errorf("without a tray: policy = %v, want regular", got)
	}
}
