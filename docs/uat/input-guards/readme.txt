UAT: hostile XML gets 2001 and the connection stays open (Phase 7, test 4)
=========================================================================

Frames:
    doctype.xml   contains <!DOCTYPE epp [<!ENTITY ...>]>
    pi.xml        contains a stray processing instruction <?evil stuff?>
                  (a leading <?xml ...?> declaration is allowed)
    deep.xml      70 levels of nested elements (limit is 64)

Run (from the repo root):

    Terminal 1:
        make mock-epp-server

    Terminal 2:
        php docs/uat/common/send.php \
            docs/uat/input-guards/doctype.xml docs/uat/common/hello.xml \
            docs/uat/input-guards/pi.xml      docs/uat/common/hello.xml \
            docs/uat/input-guards/deep.xml    docs/uat/common/hello.xml

Expected: doctype.xml, pi.xml and deep.xml each return
    2001 Command syntax error
and each hello.xml after them still gets "greeting", so the connection
stays usable. Other connections are unaffected.
