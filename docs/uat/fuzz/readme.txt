UAT: on-demand fuzzing (Phase 7, test 9)
=======================================

Run from the repo root:

    make fuzz FUZZTIME=10s

Expected:
    - Five fuzz targets run one after another, about 10s each:
        FuzzReadFrameLimit     ./pkg/epp/frame
        FuzzReadRRIFrameLimit  ./pkg/mock/rri
        FuzzParse              ./internal/eppsim/command
        FuzzResponseBuilders   ./internal/eppsim
        FuzzCheckResponse      ./internal/eppsim
    - Every target ends with PASS and no "Failing input written to testdata/fuzz/..."
    - `git status` shows no new testdata/fuzz directories.

Fuzzing is not part of the normal build:
    grep '^all:' Makefile     ->  all: lint vet test-unit build   (no fuzz)

The seed corpora still run as normal tests:
    go test -tags unit -run 'Fuzz' -v ./internal/eppsim/... | grep -c 'seed#'
