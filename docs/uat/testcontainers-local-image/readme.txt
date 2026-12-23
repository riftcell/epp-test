UAT: testcontainers module against locally built images
=======================================================

The module tests (testcontainers/eppmock) start the image named by the
EPPMOCK_IMAGE environment variable, or eppmock.DefaultImage
(riftcell/epp-mock:v1.5.0) when it is unset. Testcontainers only pulls an image
that is missing locally, so a locally built image works without any retagging.

Requires Docker. Run from the repo root.

1) Build and test in one step:
    make test-testcontainers-local
   This builds riftcell/epp-mock:dev (labelled with a dev version) and
   riftcell/epp-mock:unlabelled (no version label, used for the ErrImageTooOld
   check), then runs the module tests with EPPMOCK_IMAGE and
   EPPMOCK_UNLABELLED_IMAGE set.
   Expected: all module tests PASS, including the v1.3 option, admin, Reset and
   image-too-old tests.

2) Manual variant against an image you already built:
    EPPMOCK_IMAGE=riftcell/epp-mock:dev make test-testcontainers

3) Check the version the image reports:
    docker run --rm riftcell/epp-mock:dev --version
   The label is org.opencontainers.image.version:
    docker image inspect -f '{{ index .Config.Labels "org.opencontainers.image.version" }}' riftcell/epp-mock:dev

4) Clean up (optional):
    docker rmi riftcell/epp-mock:dev riftcell/epp-mock:unlabelled
