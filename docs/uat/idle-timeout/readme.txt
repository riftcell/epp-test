UAT: idle timeout closes silent connections (Phase 7, test 5)
============================================================

The server closes a connection after -idle-timeout without a complete frame
(default 5m, 0 disables). Env var: EPP_MOCK_IDLE_TIMEOUT.

Run (from the repo root):

    Terminal 1:
        make mock-epp-server ARGS="-idle-timeout 5s"

    Terminal 2:
      a) Idle client is dropped:
        php docs/uat/common/send.php --sleep 8 docs/uat/common/hello.xml
         Expected: "hello.xml: CONNECTION CLOSED"

      b) Active client stays connected (each gap is shorter than 5s):
        php docs/uat/common/send.php --sleep 3 docs/uat/common/hello.xml \
            --sleep 3 docs/uat/common/hello.xml --sleep 3 docs/uat/common/hello.xml
         Expected: "greeting" for every hello.xml, about 9s in total.

      c) Timeout disabled: restart terminal 1 with ARGS="-idle-timeout 0" and
         repeat (a). Expected: "greeting", no disconnect.
