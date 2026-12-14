UAT helper: send raw EPP frames to the mock EPP server
=======================================================

send.php is a minimal EPP client for manual testing. It connects over TLS
(certificate verification off, since the mock uses a self-signed cert), reads the
greeting, logs in with login.xml, then sends each XML file you pass as one
EPP frame (4-byte length header, RFC 5734) and prints one line per response:

    <elapsed> <file>: <result code> <msg>  [created name: ...]

"greeting" means the server answered with a greeting (the reply to hello.xml).
"CONNECTION CLOSED" means the server closed the connection; the script stops there.

Requirements: PHP 8 with the openssl extension. Run from the repo root.

Usage:
    php docs/uat/common/send.php [-a host:port] [--no-login] [--sleep N] frame.xml ...

    -a host:port   server address (default 127.0.0.1:7700)
    --no-login     skip the automatic login after the greeting
    --sleep N      sleep N seconds at this point in the sequence (repeatable)
    RAW=1          environment variable: also print each full XML response

Start the mock server in another terminal with:
    make mock-epp-server                     (default flags)
    make mock-epp-server ARGS="<flags>"      (e.g. ARGS="-idle-timeout 5s")

Note: since Phase 8 the mock server is stateful by default. Phase 7 UAT procedures
that send commands without logging in must start the server in stateless mode, for example:
    make mock-epp-server ARGS="-mode stateless -max-check-names 2"

Files:
    login.xml   login command sent automatically after the greeting
    hello.xml   <hello/>; the server answers with a greeting. Handy as a
                "connection still works?" probe.
