package check

import "testing"

const sampleRunAll = `check chain: 4 checks, order from BUILD.md
python: /venv/bin/python | node: node | cwd: /repo
----------------------------------------------------------------------------------------------------
[ 1/ 4] OK          scripts/checks/verify_i18n.py  (0.2s)
           | PASS: i18n ok
[ 2/ 4] KNOWN-NOISE scripts/checks/verify_label_overlap.py  (2.0s)
           | KNOWN-NOISE: no YaHei
[ 3/ 4] FAIL        scripts/checks/verify_svg.py  (0.4s)
           | FAIL: chart 1 mismatch
           | FAIL: chart 2 mismatch
----------------------------------------------------------------------------------------------------
summary: 1 OK, 1 KNOWN-NOISE, 1 FAIL
KNOWN-NOISE (allowed, does not fail the run):
  - scripts/checks/verify_label_overlap.py: no YaHei
FAIL (real failures):
  - scripts/checks/verify_svg.py: exit code 1
exit code: 1
`

func TestParseRunAllCompact(t *testing.T) {
	sum := ParseRunAll(sampleRunAll, 1)
	if sum.OK || sum.Total != 3 || sum.OKCount != 1 || sum.KnownNoise != 1 || sum.FailCount != 1 {
		t.Fatalf("summary counts = %+v", sum)
	}
	if len(sum.Failures) != 1 || sum.Failures[0].Check != "scripts/checks/verify_svg.py" {
		t.Fatalf("failures = %+v", sum.Failures)
	}
	if len(sum.Failures[0].Lines) != 2 || sum.Failures[0].Lines[0] != "FAIL: chart 1 mismatch" {
		t.Fatalf("failure lines = %v", sum.Failures[0].Lines)
	}
	if len(sum.KnownNoiseChecks) != 1 || sum.KnownNoiseChecks[0] != "scripts/checks/verify_label_overlap.py" {
		t.Fatalf("known noise = %v", sum.KnownNoiseChecks)
	}
}

func TestParseRunAllGreen(t *testing.T) {
	out := `[ 1/ 2] OK          scripts/checks/a.py  (0.1s)
           | PASS: a
[ 2/ 2] KNOWN-NOISE scripts/checks/b.py  (0.2s)
           | KNOWN-NOISE: font
summary: 1 OK, 1 KNOWN-NOISE, 0 FAIL
exit code: 0
`
	sum := ParseRunAll(out, 0)
	if !sum.OK || sum.Total != 2 || sum.OKCount != 1 || sum.KnownNoise != 1 || sum.FailCount != 0 {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestParseRunAllCrash(t *testing.T) {
	sum := ParseRunAll("Traceback: boom", 1)
	if sum.OK || sum.FailCount != 1 || len(sum.Failures) != 1 || sum.Failures[0].Check != "run_all.py" {
		t.Fatalf("crash summary = %+v", sum)
	}
}
