UAT: limit configuration via env vars, and invalid values (Phase 7, test 8)
==========================================================================

Precedence is flag > env var > default. Run from the repo root.

1) Flags are listed:
    go run ./cmd/mock-epp-server -h 2>&1 | grep -E 'idle-timeout|max-sessions|max-objects|max-queue|max-check-names'
   Expected: all five flags are listed.

2) Env var works like the flag:
    Terminal 1:
        EPP_MOCK_MAX_CHECK_NAMES=2 make mock-epp-server
    Terminal 2:
        php docs/uat/common/send.php docs/uat/max-check-names/check3.xml docs/uat/max-check-names/check2.xml
   Expected: check3.xml -> 2306, check2.xml -> 1000.

3) Flag beats env var:
    Terminal 1:
        EPP_MOCK_MAX_CHECK_NAMES=2 make mock-epp-server ARGS="-max-check-names 5"
    Terminal 2: same command as in 2)
   Expected: check3.xml -> 1000 as well.

4) Invalid env values fail startup:
    EPP_MOCK_IDLE_TIMEOUT=bogus go run ./cmd/mock-epp-server; echo "exit=$?"
    EPP_MOCK_MAX_SESSIONS=-1   go run ./cmd/mock-epp-server; echo "exit=$?"
   Expected: each prints a clear error naming the variable and exits with
   exit=1 (go run itself reports "exit status 1"); the server does not start.

Note: -max-objects / -max-queue are validated but not enforced yet (Phases 9/11).
