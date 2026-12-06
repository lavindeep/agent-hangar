package hook

import (
	"strings"
	"testing"
	"time"
)

func TestGuardReadsPastShellKeywordsEvalAndXargs(t *testing.T) {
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
		"xargs -P 2 -I {} sudo hangar accept {} < ids",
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
		"xargs grep -l hangar < files",
	}
	for _, command := range allowed {
		if Blocked(command) != "" {
			t.Errorf("%q should be allowed", command)
		}
	}
}

func TestGuardReadsNestedXargsQuickly(t *testing.T) {
	command := strings.Repeat("xargs -n 1 ", 200) + "echo"
	start := time.Now()
	if Blocked(command) != "" {
		t.Errorf("nested xargs running echo should be allowed")
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("reading nested xargs took %v", took)
	}
}
