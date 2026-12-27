package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// seccompPath は、ノードに置く rootless_build のプロファイル。
const seccompPath = "deploy/base/node-setup/rootless-build.json"

// checkSeccomp は、ノードに置くプロファイルが OCI の形式で、ビルドに要らない危ないシステムコールを許さないことを確かめる。
// Docker の形式(includes、excludes)は kubelet が読み飛ばし、capability の条件が消えて、全部許すことになる。
// サービスのテストではなくここで確かめるのは、サービスの Docker のビルドには deploy/ が入らないため。
func checkSeccomp(root string) ([]finding, error) {
	raw, err := os.ReadFile(filepath.Join(root, seccompPath)) //nolint:gosec // 決まった名前のファイルだけを読む
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var profile struct {
		DefaultAction string           `json:"defaultAction"`
		Syscalls      []map[string]any `json:"syscalls"`
	}
	if err := json.Unmarshal(raw, &profile); err != nil {
		return nil, err
	}
	var findings []finding
	report := func(message string) {
		findings = append(findings, finding{location: seccompPath, message: message})
	}
	if profile.DefaultAction != "SCMP_ACT_ERRNO" {
		report("defaultAction は SCMP_ACT_ERRNO(既定は拒否)にする")
	}
	forbidden := []any{"bpf", "perf_event_open", "open_by_handle_at", "init_module", "finit_module", "reboot", "kexec_load"}
	for _, rule := range profile.Syscalls {
		for key := range rule {
			if !slices.Contains([]string{"names", "action", "args", "errnoRet"}, key) {
				report("OCI の形式に無い項目 " + key + " がある(kubelet は読み飛ばす)")
			}
		}
		names, _ := rule["names"].([]any)
		if rule["action"] != "SCMP_ACT_ALLOW" {
			continue
		}
		for _, name := range names {
			if slices.Contains(forbidden, name) {
				report("ビルドに要らないシステムコールを許している: " + name.(string))
			}
		}
	}
	return findings, nil
}
