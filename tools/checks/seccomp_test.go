package main

import "testing"

// TestCheckSeccomp_Format は、Docker の形式と、危ないシステムコールの許可を指摘することを確かめる。
func TestCheckSeccomp_Format(test *testing.T) {
	cases := []struct {
		name     string
		body     string
		findings int
	}{
		{"決まりどおり", `{"defaultAction":"SCMP_ACT_ERRNO","syscalls":[{"names":["unshare"],"action":"SCMP_ACT_ALLOW"}]}`, 0},
		{"既定が許可", `{"defaultAction":"SCMP_ACT_ALLOW","syscalls":[]}`, 1},
		{"Docker の形式と bpf", `{"defaultAction":"SCMP_ACT_ERRNO","syscalls":[{"names":["bpf"],"action":"SCMP_ACT_ALLOW","includes":{}}]}`, 2},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			root := test.TempDir()
			writeFile(test, root, seccompPath, testCase.body)
			findings, err := checkSeccomp(root)
			if err != nil || len(findings) != testCase.findings {
				test.Errorf("指摘 %d 件のはずが %v(%v)", testCase.findings, findings, err)
			}
		})
	}
}
