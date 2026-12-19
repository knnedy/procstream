package collector

import (
	"os"
	"regexp"
	"strings"
)

var (
	dockerID = regexp.MustCompile(`(?:docker-|/docker/)([0-9a-f]{12})[0-9a-f]{52}`)
	podmanID = regexp.MustCompile(`libpod-(?:conmon-)?([0-9a-f]{12})[0-9a-f]{52}`)
	criID    = regexp.MustCompile(`(?:cri-containerd-|crio-)([0-9a-f]{12})[0-9a-f]{52}`)
	lxcName  = regexp.MustCompile(`lxc\.payload\.([^/]+)`)
	machine  = regexp.MustCompile(`machine-([^/]+)\.scope`)
)

// placement reads which service and container a process runs in from its cgroup.
func placement(pid string) (service string, user bool, container string) {
	b, err := os.ReadFile("/proc/" + pid + "/cgroup")
	if err != nil {
		return "", false, ""
	}
	return parseCgroup(string(b))
}

// parseCgroup takes the unified (v2) line, or the systemd one on v1, and names the
// innermost .service unit and any container.
func parseCgroup(s string) (service string, user bool, container string) {
	path := ""
	for _, line := range strings.Split(s, "\n") {
		if p, ok := strings.CutPrefix(line, "0::"); ok {
			path = p
			break
		}
		if _, p, ok := strings.Cut(line, ":name=systemd:"); ok {
			path = p
		}
	}
	switch {
	case dockerID.MatchString(path):
		container = "docker " + dockerID.FindStringSubmatch(path)[1]
	case podmanID.MatchString(path):
		container = "podman " + podmanID.FindStringSubmatch(path)[1]
	case criID.MatchString(path):
		container = "kubernetes " + criID.FindStringSubmatch(path)[1]
	case strings.Contains(path, "kubepods"):
		container = "kubernetes"
	case lxcName.MatchString(path):
		container = "lxc " + lxcName.FindStringSubmatch(path)[1]
	case machine.MatchString(path):
		container = "machine " + strings.ReplaceAll(machine.FindStringSubmatch(path)[1], `\x2d`, "-")
	}
	parts := strings.Split(path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if strings.HasSuffix(p, ".service") && !strings.HasPrefix(p, "user@") {
			return strings.TrimSuffix(p, ".service"), strings.Contains(path, "/user@"), container
		}
	}
	return "", false, container
}
