package hook

import "testing"

func TestGuardReadsPastShellKeywordsAndCommandRunners(t *testing.T) {
	blocked := []string{
		"if true; then hangar accept 1; fi",
		"if hangar accept 1; then echo done; fi",
		"if false; then :; else hangar accept 1; fi",
		"for i in 1 2; do hangar accept $i; done",
		"while true; do hangar rollback 1; done",
		"{ hangar accept 1; }",
		"! hangar accept 1",
		`eval "hangar accept 1"`,
		"eval hangar mode auto",
		"echo 1 | xargs hangar accept",
		"xargs -n 1 hangar accept < ids",
		"xargs -I{} hangar accept {} < ids",
		"xargs -P 2 -I {} sudo hangar accept {} < ids",
		"xargs --max-args 1 hangar accept < ids",
		"xargs -rn 1 hangar accept < ids",
		"xargs -n 1 < ids hangar accept",
		"< ids xargs hangar accept",
		"2>/dev/null hangar accept 1",
		"> log hangar mode auto",
		"sh -c '>build.log; hangar accept 1'",
		`>"build log" hangar accept 1`,
		"echo >$(hangar accept 1)",
		"xargs -Iid hangar accept id < ids",
		"hangar &>log accept 1",
		"hangar >|log accept 1",
	}
	for _, command := range blocked {
		if Blocked(command) == "" {
			t.Errorf("%q should be blocked", command)
		}
	}
	allowed := []string{
		"if grep -q then notes; then echo then; fi",
		"echo do hangar accept 1",
		`eval "echo hangar accept 1"`,
		"xargs -n 1 echo hangar accept < ids",
		"xargs grep -l hangar < files",
		"xargs -0 -n 1 grep -l hangar < files",
		"xargs -0 echo hangar accept < ids",
		"xargs -I{} echo hangar accept {} < ids",
		"xargs -Iid echo hangar accept id < ids",
		"sh -c '>build.log' 'hangar accept'",
		"make 2>&1 > 'hangar accept'",
		"printf '%s\\n' &>inventory.txt hangar accept",
		"xargs -n '1'<items echo hangar accept",
		"sh -c ''>log 'hangar accept'",
		"grep -c accept < hangar.log > counts",
	}
	for _, command := range allowed {
		if reason := Blocked(command); reason != "" {
			t.Errorf("%q should be allowed", command)
		}
	}
}
