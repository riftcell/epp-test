UAT: names-per-check cap returns 2306 (Phase 7, test 7)
======================================================

-max-check-names limits the names in one check command (default 100). A check
with more names gets result 2306 and the connection stays open.
Env var: EPP_MOCK_MAX_CHECK_NAMES.

Frames:
    check3.xml   domain:check with 3 names
    check2.xml   domain:check with 2 names

Run (from the repo root):

    Terminal 1:
        make mock-epp-server ARGS="-max-check-names 2"

    Terminal 2:
        php docs/uat/common/send.php docs/uat/max-check-names/check3.xml docs/uat/max-check-names/check2.xml

Expected:
    check3.xml: 2306 ...
    check2.xml: 1000 Command completed successfully
