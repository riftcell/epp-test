UAT: session cap refuses extra connections (Phase 7, test 6)
===========================================================

-max-sessions limits concurrent EPP connections (default 256). Connections over
the cap are logged and closed before the greeting. Env var: EPP_MOCK_MAX_SESSIONS.

Run (from the repo root):

    Terminal 1:
        make mock-epp-server ARGS="-max-sessions 1"

    Terminal 2 (holds the only slot for 20s):
        php docs/uat/common/send.php --sleep 20 docs/uat/common/hello.xml

    Terminal 3 (while terminal 2 is sleeping):
        php docs/uat/common/send.php

Expected:
    - Terminal 3 prints "greeting: CONNECTION CLOSED".
    - Terminal 1 logs the refused connection.
    - After terminal 2 finishes, running terminal 3's command again
      gets "greeting" and "login: 1000".
