//go:build unit

package admin_test

func init() {
	registerSnippets("../../docs/how-to-polling.md", map[string]string{
		"pollFormatEurid": pollFormatEuridSample,
	})
	registerSnippets("../../docs/how-to-transfers.md", map[string]string{
		"foa3Notify": foa3NotifySample,
	})
}
