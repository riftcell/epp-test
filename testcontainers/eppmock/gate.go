package eppmock

import (
	"context"
	"fmt"

	"github.com/testcontainers/testcontainers-go"
)

// versionGate returns a customizer that checks the image version label after
// the container is created and before it is started (D-02). It returns nil
// when no v1.3 option was requested, so old images keep working with v0.1.0
// options (D-03).
func versionGate(o *options) testcontainers.ContainerCustomizer {
	if len(o.requires) == 0 {
		return nil
	}
	hook := func(ctx context.Context, c testcontainers.Container) error {
		dc, ok := c.(*testcontainers.DockerContainer)
		if !ok {
			return fmt.Errorf("eppmock: unexpected container type %T", c)
		}
		info, err := dc.Inspect(ctx)
		if err != nil {
			return fmt.Errorf("eppmock: inspect container: %w", err)
		}
		label := ""
		if info.Config != nil {
			label = info.Config.Labels[VersionLabel]
		}
		return checkImageVersion(o.image, label, o.requires)
	}
	return testcontainers.WithAdditionalLifecycleHooks(testcontainers.ContainerLifecycleHooks{
		PostCreates: []testcontainers.ContainerHook{hook},
	})
}
