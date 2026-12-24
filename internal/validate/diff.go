package validate

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	maxMutations = 200

	attributionDefault = "api-default"
	attributionUnknown = "unattributed"
)

var serverManaged = map[string]bool{
	"/status":                     true,
	"/metadata/uid":               true,
	"/metadata/resourceVersion":   true,
	"/metadata/generation":        true,
	"/metadata/creationTimestamp": true,
	"/metadata/managedFields":     true,
	"/metadata/selfLink":          true,
}

const podSpec = `(/spec/jobTemplate)?/spec/template/spec`

var defaulted = compile(
	`/spec/(progressDeadlineSeconds|revisionHistoryLimit|replicas|strategy|updateStrategy|podManagementPolicy|minReadySeconds|persistentVolumeClaimRetentionPolicy|ordinals)(/.*)?`,
	`(/spec/jobTemplate)?/spec/(backoffLimit|completionMode|completions|parallelism|suspend|podReplacementPolicy|manualSelector)`,
	`/spec/(concurrencyPolicy|failedJobsHistoryLimit|successfulJobsHistoryLimit|suspend)`,
	`(/spec/jobTemplate)?/spec/podFailurePolicy/rules/\d+/onPodConditions/\d+/status`,
	`/spec/selector(/matchLabels(/batch\.kubernetes\.io~1controller-uid)?)?`,
	`/spec/template/metadata/labels(/(batch\.kubernetes\.io~1(controller-uid|job-name)|controller-uid|job-name))?`,
	`(/spec/jobTemplate|/spec/jobTemplate/spec/template|/spec/template)/metadata(/creationTimestamp)?`,
	`/metadata/annotations(/deprecated\.daemonset\.template\.generation)?`,
	`/metadata/labels/(batch\.kubernetes\.io~1(controller-uid|job-name)|controller-uid|job-name)`,
	`/spec/volumeClaimTemplates/\d+/(apiVersion|kind|status|metadata/creationTimestamp|spec/volumeMode)(/.*)?`,
	podSpec+`/(dnsPolicy|restartPolicy|schedulerName|terminationGracePeriodSeconds|serviceAccount|enableServiceLinks|securityContext)`,
	podSpec+`/(containers|initContainers)/\d+/(imagePullPolicy|resources|terminationMessagePath|terminationMessagePolicy)`,
	podSpec+`/(containers|initContainers)/\d+/ports/\d+/protocol`,
	podSpec+`/(containers|initContainers)/\d+/env/\d+/valueFrom/fieldRef/apiVersion`,
	podSpec+`/(containers|initContainers)/\d+/env/\d+/valueFrom/fileKeyRef/optional`,
	podSpec+`/(containers|initContainers)/\d+/env/\d+/valueFrom/resourceFieldRef/divisor`,
	podSpec+`/(containers|initContainers)/\d+/(livenessProbe|readinessProbe|startupProbe)/(failureThreshold|periodSeconds|successThreshold|timeoutSeconds|httpGet/scheme|httpGet/path|grpc/service)`,
	podSpec+`/(containers|initContainers)/\d+/lifecycle/(postStart|preStop)/httpGet/(scheme|path)`,
	podSpec+`/(containers|initContainers)/\d+/securityContext/procMount`,
	podSpec+`/volumes/\d+/(secret|configMap|downwardAPI|projected)/defaultMode`,
	podSpec+`/volumes/\d+/(downwardAPI|projected/sources/\d+/downwardAPI)/items/\d+/(fieldRef/apiVersion|resourceFieldRef/divisor)`,
	podSpec+`/volumes/\d+/projected/sources/\d+/serviceAccountToken/expirationSeconds`,
	podSpec+`/volumes/\d+/(hostPath/type|emptyDir)`,
	podSpec+`/volumes/\d+/ephemeral/volumeClaimTemplate/(metadata(/creationTimestamp)?|spec/volumeMode)`,
	podSpec+`/topologySpreadConstraints/\d+/(nodeAffinityPolicy|nodeTaintsPolicy)`,
)

var serviceDefaulted = compile(
	`/spec/(clusterIP|clusterIPs|ipFamilies|ipFamilyPolicy|internalTrafficPolicy|externalTrafficPolicy|sessionAffinity|sessionAffinityConfig|type|allocateLoadBalancerNodePorts|healthCheckNodePort)(/.*)?`,
	`/spec/ports/\d+/(protocol|targetPort|nodePort)`,
)

func compile(patterns ...string) *regexp.Regexp {
	return regexp.MustCompile(`^(` + strings.Join(patterns, "|") + `)$`)
}

var requestPath = regexp.MustCompile(`^(.*/resources)/requests/([^/]+)$`)

var zeroOmitted = map[string]bool{
	"clusterIP": true, "concurrencyPolicy": true, "description": true, "dnsPolicy": true, "failureThreshold": true, "imagePullPolicy": true,
	"periodSeconds": true, "podManagementPolicy": true, "protocol": true, "restartPolicy": true, "schedulerName": true, "sessionAffinity": true,
	"successThreshold": true, "terminationMessagePath": true, "terminationMessagePolicy": true, "timeoutSeconds": true, "type": true, "externalName": true, "fsType": true, "healthCheckNodePort": true, "host": true,
	"hostIP": true, "hostIPC": true, "hostNetwork": true, "hostPID": true, "hostPort": true, "hostname": true,
	"initialDelaySeconds": true, "loadBalancerIP": true, "medium": true, "minReadySeconds": true, "nodeName": true, "nodePort": true,
	"paused": true, "priorityClassName": true, "publishNotReadyAddresses": true, "readOnly": true, "serviceAccount": true,
	"serviceAccountName": true, "stdin": true, "stdinOnce": true, "subPath": true, "subPathExpr": true, "subdomain": true,
	"tty": true, "value": true, "weight": true, "workingDir": true,
}

var meaningfulEmpty = map[string]bool{
	"emptyDir": true, "labelSelector": true, "namespaceSelector": true, "podSelector": true, "selector": true,
}

type differ struct {
	kind string
	root map[string]any
	out  []contract.MutationPath
}

func differences(sent, returned map[string]any, kind string) (list []contract.MutationPath, truncated bool) {
	d := &differ{kind: kind, root: sent}
	d.maps("", sent, returned)
	sort.SliceStable(d.out, func(i, j int) bool {
		a, b := d.out[i], d.out[j]
		if a.Attribution != b.Attribution {
			return a.Attribution == attributionUnknown
		}
		return a.Path < b.Path
	})
	if len(d.out) > maxMutations {
		return d.out[:maxMutations], true
	}
	return d.out, false
}

func unset(path string, v any) bool {
	name := path[strings.LastIndexByte(path, '/')+1:]
	switch x := v.(type) {
	case nil:
		return true
	case map[string]any:
		if meaningfulEmpty[name] {
			return false
		}
		for k, item := range x {
			if !unset(path+"/"+input.Escape(k), item) {
				return false
			}
		}
		return true
	case []any:
		return len(x) == 0
	case string:
		return x == "" && zeroOmitted[name]
	case bool:
		return !x && zeroOmitted[name]
	case float64:
		return x == 0 && zeroOmitted[name]
	}
	return false
}

func (d *differ) add(path, change string, value any) {
	attribution := attributionUnknown
	if change == "added" && d.isDefault(path, value) {
		attribution = attributionDefault
	}
	d.out = append(d.out, contract.MutationPath{Path: evidence.SafeText(path), Change: change, Attribution: attribution})
}

func (d *differ) isDefault(path string, value any) bool {
	if d.kind == "Service" {
		return serviceDefaulted.MatchString(path)
	}
	if m := requestPath.FindStringSubmatch(path); m != nil {
		limits, _ := at(d.root, m[1]+"/limits").(map[string]any)
		limit := limits[unescape(m[2])]
		return limit != nil && same(path, limit, value)
	}
	return defaulted.MatchString(path)
}

func unescape(segment string) string {
	return strings.ReplaceAll(strings.ReplaceAll(segment, "~1", "/"), "~0", "~")
}

func at(root any, pointer string) any {
	for _, segment := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		switch v := root.(type) {
		case map[string]any:
			root = v[unescape(segment)]
		case []any:
			i, err := strconv.Atoi(segment)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}
			root = v[i]
		default:
			return nil
		}
	}
	return root
}

func (d *differ) maps(path string, sent, returned map[string]any) {
	keys := map[string]bool{}
	for k := range sent {
		keys[k] = true
	}
	for k := range returned {
		keys[k] = true
	}
	ordered := make([]string, 0, len(keys))
	for k := range keys {
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)
	for _, k := range ordered {
		at := path + "/" + input.Escape(k)
		if serverManaged[at] {
			continue
		}
		before, had := sent[k]
		after, has := returned[k]
		d.value(at, before, had, after, has)
	}
}

func (d *differ) value(path string, before any, had bool, after any, has bool) {
	switch {
	case (!had || unset(path, before)) && (!has || unset(path, after)):
		return
	case !had || unset(path, before):
		d.added(path, after)
	case !has || unset(path, after):
		d.add(path, "removed", nil)
	default:
		d.both(path, before, after)
	}
}

func (d *differ) added(path string, after any) {
	if m, ok := after.(map[string]any); ok && len(m) > 0 {
		before := len(d.out)
		d.maps(path, nil, m)
		if len(d.out) > before {
			return
		}
	}
	d.add(path, "added", after)
}

func (d *differ) both(path string, before, after any) {
	switch b := before.(type) {
	case map[string]any:
		if a, ok := after.(map[string]any); ok {
			d.maps(path, b, a)
			return
		}
	case []any:
		if a, ok := after.([]any); ok {
			d.lists(path, b, a)
			return
		}
	}
	if !same(path, before, after) {
		d.add(path, "changed", after)
	}
}

var quantityPath = regexp.MustCompile(`/(resources|resourceClaims|capacity|limits|requests)/|/sizeLimit$|/divisor$`)

func same(path string, before, after any) bool {
	if reflect.DeepEqual(before, after) {
		return true
	}
	if !quantityPath.MatchString(path) {
		return false
	}
	a, errA := resource.ParseQuantity(literal(before))
	b, errB := resource.ParseQuantity(literal(after))
	return errA == nil && errB == nil && a.Cmp(b) == 0
}

func literal(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if n, ok := v.(json.Number); ok {
		return n.String()
	}
	return fmt.Sprint(v)
}

func names(list []any) map[string]int {
	out := make(map[string]int, len(list))
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil
		}
		name, _ := m["name"].(string)
		if name == "" {
			return nil
		}
		if _, dup := out[name]; dup {
			return nil
		}
		out[name] = i
	}
	return out
}

func reordered(old, current map[string]int) bool {
	common := make([]string, 0, len(old))
	for name := range old {
		if _, ok := current[name]; ok {
			common = append(common, name)
		}
	}
	sort.Slice(common, func(i, j int) bool { return old[common[i]] < old[common[j]] })
	for i := 1; i < len(common); i++ {
		if current[common[i]] < current[common[i-1]] {
			return true
		}
	}
	return false
}

func (d *differ) lists(path string, before, after []any) {
	old, current := names(before), names(after)
	if old != nil && current != nil {
		if reordered(old, current) {
			d.add(path, "changed", nil)
		}
		for i, item := range after {
			at := path + "/" + strconv.Itoa(i)
			name, _ := item.(map[string]any)["name"].(string)
			if j, ok := old[name]; ok {
				d.both(at, before[j], item)
				continue
			}
			d.add(at, "added", item)
		}
		for i, item := range before {
			name, _ := item.(map[string]any)["name"].(string)
			if _, ok := current[name]; !ok {
				d.add(path+"/"+strconv.Itoa(i), "removed", nil)
			}
		}
		return
	}
	for i := 0; i < len(before) || i < len(after); i++ {
		at := path + "/" + strconv.Itoa(i)
		switch {
		case i >= len(before):
			d.add(at, "added", after[i])
		case i >= len(after):
			d.add(at, "removed", nil)
		default:
			d.both(at, before[i], after[i])
		}
	}
}
