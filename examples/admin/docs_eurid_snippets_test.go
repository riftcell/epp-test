//go:build unit

package admin_test

func init() {
	registerSnippets("../../docs/how-to-eurid-deletion.md", map[string]string{
		"euridAliasExt":       euridAliasExtSample,
		"euridScheduleDelete": euridScheduleDeleteSample,
		"euridQuarantineInfo": euridQuarantineInfoSample,
	})
	registerSnippets("../../docs/profiles/eurid.md", map[string]string{
		"euridPollWording": euridPollWordingSample,
	})
}
