//go:build unit

package admin_test

func init() {
	registerSnippets("../../docs/how-to-nicat-deletion.md", map[string]string{
		"autoContactCreate":  autoContactCreateSample,
		"autoContactCreData": autoContactCreDataSample,
		"nicatSchedule":      nicatScheduleSample,
		"nicatWithdraw":      nicatWithdrawSample,
	})
	registerSnippets("../../docs/how-to-domains.md", map[string]string{
		"hostAttrNS": hostAttrNSSample,
	})
	registerSnippets("../../docs/how-to-transfers.md", map[string]string{
		"domaintransferRequest": transferRequestSample,
	})
	registerSnippets("../../docs/how-to-dnssec-and-rgp.md", map[string]string{
		"rgpRestoreRequest": rgpRestoreRequestSample,
	})
}
