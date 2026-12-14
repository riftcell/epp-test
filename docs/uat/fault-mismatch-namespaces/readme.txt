UAT: fault mismatch fires regardless of namespace prefix (Phase 7, test 3)
=========================================================================

Checks that a command is recognised by its namespace URI, not its prefix.
The same domain create is written three ways:

    create-domain-prefix.xml   <domain:create xmlns:domain="...domain-1.0">  (a.example)
    create-d-prefix.xml        <d:create xmlns:d="...domain-1.0">            (b.example)
    create-default-ns.xml      <create xmlns="...domain-1.0">                (c.example)

Run (from the repo root):

    Terminal 1:
        make mock-epp-server ARGS="-fault-mismatch domain:create"

    Terminal 2:
        php docs/uat/common/send.php \
            docs/uat/fault-mismatch-namespaces/create-domain-prefix.xml \
            docs/uat/fault-mismatch-namespaces/create-d-prefix.xml \
            docs/uat/fault-mismatch-namespaces/create-default-ns.xml

Expected: all three creates return 1000 with
    [created name: mismatch-sentinel.example]
instead of a.example / b.example / c.example.

Control: without -fault-mismatch, each create shows its own name.
