# Index

The request DOC-10 is mentioned here in prose only.

## Fault injection

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Change faults at runtime | FAULT-03 | [Runtime](how-to-a.md#runtime), [Other](profiles/eurid.md#other) | [`examples/faults/a_test.go`](../examples/faults/a_test.go) (`TestA`, `TestB`), [`examples/admin/b_test.go`](../examples/admin/b_test.go) (`TestC`) |
| Second | EVT-01 | [Locks](how-to-polling.md#locks) | [`examples/admin/c_test.go`](../examples/admin/c_test.go) (`TestD`) |
| Shared | EVT-02 | [Locks](how-to-polling.md#locks) | [`examples/faults/z_test.go`](../examples/faults/z_test.go) (`TestZ`) |
| Short | X-1 | [Only](a.md#only) |

## Planned (not in v1.5)

| Request | Candidate | Status | Notes |
|---------|-----------|--------|-------|
| Something later | FAULT-F3 | v1.6 candidate | none |

## eppmock docker samples (DOC-08)

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Run in Docker | DOC-08 | [Docker](how-to-docker.md#docker) | [`testcontainers/eppmock/x_test.go`](../testcontainers/eppmock/x_test.go) (`TestX`) |
