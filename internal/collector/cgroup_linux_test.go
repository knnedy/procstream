package collector

import "testing"

func TestParseCgroup(t *testing.T) {
	id := "3f2a9c1b12ab" + "0123456789abcdef0123456789abcdef0123456789abcdef0123"
	for in, want := range map[string]struct {
		svc  string
		user bool
		ctr  string
	}{
		"0::/system.slice/systemd-resolved.service\n":                                                     {"systemd-resolved", false, ""},
		"0::/user.slice/user-1000.slice/user@1000.service/session.slice/org.gnome.Shell@ubuntu.service\n": {"org.gnome.Shell@ubuntu", true, ""},
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-firefox-1234.scope\n":       {"", false, ""},
		"0::/system.slice/docker-" + id + ".scope\n":                                                      {"", false, "docker 3f2a9c1b12ab"},
		"0::/user.slice/user-1000.slice/user@1000.service/user.slice/libpod-" + id + ".scope/container\n": {"", false, "podman 3f2a9c1b12ab"},
		"12:name=systemd:/docker/" + id + "\n1:cpu:/docker/" + id + "\n":                                  {"", false, "docker 3f2a9c1b12ab"},
		"0::/machine.slice/machine-debian\\x2dtest.scope/payload\n":                                       {"", false, "machine debian-test"},
	} {
		svc, user, ctr := parseCgroup(in)
		if svc != want.svc || user != want.user || ctr != want.ctr {
			t.Errorf("%q: got %q %v %q, want %+v", in, svc, user, ctr, want)
		}
	}
}
