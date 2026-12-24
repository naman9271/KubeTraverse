package admission

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
)

type Level string

const (
	Privileged Level = "privileged"
	Baseline   Level = "baseline"
	Restricted Level = "restricted"
)

func validLevel(s string) bool {
	return s == string(Privileged) || s == string(Baseline) || s == string(Restricted)
}

var baselineCapabilities = set("AUDIT_WRITE", "CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "KILL", "MKNOD", "NET_BIND_SERVICE", "SETFCAP", "SETGID", "SETPCAP", "SETUID", "SYS_CHROOT")

var restrictedVolumes = set("configMap", "csi", "downwardAPI", "emptyDir", "ephemeral", "image", "persistentVolumeClaim", "projected", "secret")

var sysctlIntroduced = map[string]int{
	"kernel.shm_rmid_forced":              0,
	"net.ipv4.ip_local_port_range":        0,
	"net.ipv4.tcp_syncookies":             0,
	"net.ipv4.ping_group_range":           0,
	"net.ipv4.ip_unprivileged_port_start": 0,
	"net.ipv4.ip_local_reserved_ports":    27,
	"net.ipv4.tcp_keepalive_time":         29,
	"net.ipv4.tcp_fin_timeout":            29,
	"net.ipv4.tcp_keepalive_intvl":        29,
	"net.ipv4.tcp_keepalive_probes":       29,
	"net.ipv4.tcp_rmem":                   32,
	"net.ipv4.tcp_wmem":                   32,
	"net.ipv4.tcp_slow_start_after_idle":  37,
	"net.ipv4.tcp_notsent_lowat":          37,
}

func set(items ...string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, i := range items {
		out[i] = true
	}
	return out
}

type evaluation struct {
	w          *graph.Workload
	pod        map[string]any
	minor      int
	windows    bool
	userns     bool
	violations []string
	seen       map[string]bool
}

func (e *evaluation) forbid(control string) {
	if !e.seen[control] {
		e.seen[control] = true
		e.violations = append(e.violations, control)
	}
}

func (e *evaluation) contexts() []map[string]any {
	out := []map[string]any{e.pod}
	for _, c := range e.w.Containers {
		out = append(out, input.Map(c.Body, "securityContext"))
	}
	return out
}

func Violations(w *graph.Workload, level Level, minor int) []string {
	e := &evaluation{w: w, pod: input.Map(w.Spec, "securityContext"), minor: minor, seen: map[string]bool{}}
	e.windows = input.String(w.Spec, "os", "name") == "windows"
	hostUsers, set := input.Bool(w.Spec, "hostUsers")
	e.userns = set && !hostUsers
	switch level {
	case Baseline:
		e.shared()
		e.baselineOnly()
	case Restricted:
		e.shared()
		e.restrictedOnly()
	}
	return e.violations
}

func (e *evaluation) shared() {
	for _, name := range []string{"hostNetwork", "hostPID", "hostIPC"} {
		if on, _ := input.Bool(e.w.Spec, name); on {
			e.forbid(name)
		}
	}
	for _, s := range input.List(e.pod, "sysctls") {
		since, known := sysctlIntroduced[input.String(s, "name")]
		if !known || e.minor < since {
			e.forbid("unsafe sysctls")
		}
	}
	for _, c := range e.contexts() {
		if on, _ := input.Bool(c, "privileged"); on {
			e.forbid("privileged containers")
		}
		if on, _ := input.Bool(c, "windowsOptions", "hostProcess"); on {
			e.forbid("Windows HostProcess containers")
		}
		if profile := input.Map(c, "appArmorProfile"); profile != nil {
			if t := input.String(profile, "type"); t != "RuntimeDefault" && t != "Localhost" {
				e.forbid("AppArmor profile override")
			}
		}
		if options := input.Map(c, "seLinuxOptions"); options != nil {
			t := input.String(options, "type")
			allowed := t == "" || t == "container_t" || t == "container_init_t" || t == "container_kvm_t" || t == "container_engine_t" && e.minor >= 31
			if !allowed || input.String(options, "user") != "" || input.String(options, "role") != "" {
				e.forbid("custom SELinux options")
			}
		}
	}
	for k, v := range input.Map(e.w.Meta, "annotations") {
		s, _ := v.(string)
		if strings.HasPrefix(k, evidence.AnnotationAppArmorPrefix) && s != "" && s != "runtime/default" && !strings.HasPrefix(s, "localhost/") {
			e.forbid("AppArmor profile override")
		}
	}
	for _, c := range e.w.Containers {
		for _, p := range input.List(c.Body, "ports") {
			if n, _ := input.Int(p, "hostPort"); n != 0 {
				e.forbid("hostPort")
			}
		}
		if e.minor >= 34 {
			for _, path := range [][]string{{"livenessProbe"}, {"readinessProbe"}, {"startupProbe"}, {"lifecycle", "postStart"}, {"lifecycle", "preStop"}} {
				handler := input.Map(c.Body, path...)
				if input.String(handler, "httpGet", "host") != "" || input.String(handler, "tcpSocket", "host") != "" {
					e.forbid("host field in probes or lifecycle hooks")
				}
			}
		}
	}
}

func (e *evaluation) procMount(relax bool) {
	if relax && e.userns {
		return
	}
	for _, c := range e.w.Containers {
		if mount, ok := input.StringOK(c.Body, "securityContext", "procMount"); ok && mount != "Default" {
			e.forbid("unmasked procMount")
		}
	}
}

func validSeccomp(profile map[string]any) bool {
	t := input.String(profile, "type")
	return t == "RuntimeDefault" || t == "Localhost"
}

func (e *evaluation) baselineOnly() {
	e.procMount(e.minor >= 35)
	for _, v := range e.w.Volumes() {
		if input.Map(v.Body, "hostPath") != nil {
			e.forbid("hostPath volumes")
		}
	}
	for _, c := range e.w.Containers {
		for _, name := range input.Strings(c.Body, "securityContext", "capabilities", "add") {
			if !baselineCapabilities[name] {
				e.forbid("added capabilities")
			}
		}
	}
	for _, c := range e.contexts() {
		if profile := input.Map(c, "seccompProfile"); profile != nil && !validSeccomp(profile) {
			e.forbid("Unconfined seccomp profile")
		}
	}
}

func (e *evaluation) restrictedOnly() {
	e.procMount(false)
	for _, v := range e.w.Volumes() {
		if !restrictedVolume(v.Body) {
			e.forbid("restricted volume types")
		}
	}
	for _, c := range e.w.Containers {
		if mode, ok := input.StringOK(c.Body, "securityContext", "cgroupOptions", "mountMode"); ok && mode != "ReadOnly" {
			e.forbid("writable cgroup mounts")
		}
	}
	e.nonRoot()
	if e.windows && e.minor >= 25 {
		return
	}
	podSeccomp := input.Map(e.pod, "seccompProfile")
	if podSeccomp != nil && !validSeccomp(podSeccomp) {
		e.forbid("seccompProfile is not RuntimeDefault or Localhost")
	}
	for _, c := range e.w.Containers {
		security := input.Map(c.Body, "securityContext")
		if escalate, ok := input.Bool(security, "allowPrivilegeEscalation"); !ok || escalate {
			e.forbid("allowPrivilegeEscalation is not false")
		}
		if e.minor >= 22 && !contains(input.Strings(security, "capabilities", "drop"), "ALL") {
			e.forbid("capabilities do not drop ALL")
		}
		for _, name := range input.Strings(security, "capabilities", "add") {
			if e.minor >= 22 && name != "NET_BIND_SERVICE" || !baselineCapabilities[name] {
				e.forbid("added capabilities")
			}
		}
		own := input.Map(security, "seccompProfile")
		if own != nil && !validSeccomp(own) || own == nil && (podSeccomp == nil || !validSeccomp(podSeccomp)) {
			e.forbid("seccompProfile is not RuntimeDefault or Localhost")
		}
	}
}

func (e *evaluation) nonRoot() {
	if e.userns && e.minor >= 35 {
		return
	}
	podNonRoot, podSet := input.Bool(e.pod, "runAsNonRoot")
	if podSet && !podNonRoot {
		e.forbid("runAsNonRoot is not true")
	}
	for _, c := range e.contexts() {
		if user, ok := input.Int(c, "runAsUser"); ok && user == 0 && e.minor >= 23 {
			e.forbid("runAsUser is 0")
		}
	}
	for _, c := range e.w.Containers {
		if nonRoot, ok := input.Bool(c.Body, "securityContext", "runAsNonRoot"); ok && !nonRoot || !ok && !podNonRoot {
			e.forbid("runAsNonRoot is not true")
		}
	}
}

func restrictedVolume(body map[string]any) bool {
	sources := 0
	for k, v := range body {
		if k == "name" || v == nil {
			continue
		}
		if restrictedVolumes[k] {
			return true
		}
		sources++
	}
	return sources == 0
}

func contains(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}
