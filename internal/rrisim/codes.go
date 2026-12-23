package rrisim

import (
	"fmt"
	"strings"
)

// Code is one message code the simulator can emit. Key is "ERROR", "WARNING"
// or "INFO" (explicit: 53000080013 is INFO although its first digit is 5, per
// the DENIC CHHOLDER example).
type Code struct{ ID, Key, Text, Source, Confidence string }

const (
	srcDoc  = "DENIC-29 handbook"
	srcCLI  = "go-rriclient mockserver"
	srcMock = "mock assumption"
	mockSfx = " [mock: assumption, unverified]"
)

// Msg builds a message from the code with optional sanitised extra detail.
func (c Code) Msg(extra ...string) Msg {
	t := c.Text
	if len(extra) > 0 {
		t += " [" + Sanitize(strings.Join(extra, " ")) + "]"
	}
	return Msg{Code: c, Text: Sanitize(t)}
}

// The message codes the simulator can emit, keyed by their DENIC RRI result code.
var (
	CodeLoginFirst              = Code{"83000000010", "ERROR", "Please login first", srcCLI, "MEDIUM"}
	CodeUnauthorized            = Code{"53000020002", "ERROR", "Unauthorized request", srcDoc, "HIGH"}
	CodeBadKV                   = Code{"63000000006", "ERROR", "The request has an invalid key/value pair format", srcDoc, "HIGH"}
	CodeActionMissing           = Code{"63000040110", "ERROR", `Keyword "Action" cannot be recognized`, srcDoc, "HIGH"}
	CodeActionBad               = Code{"63000060102", "ERROR", `Inadmissible value for keyword "Action"`, srcDoc, "HIGH"}
	CodeVersionMissing          = Code{"63000040410", "ERROR", `Keyword "Version" cannot be recognized`, srcDoc, "LOW"}
	CodeVersionBad              = Code{"63000060402", "ERROR", `Inadmissible value for keyword "Version"`, srcDoc, "MEDIUM"}
	CodeBadChars                = Code{"63000060008", "ERROR", "Invalid characters in request", srcDoc, "MEDIUM"}
	CodeValueTooLong            = Code{"63000060015", "ERROR", "Value too long", srcDoc, "MEDIUM"}
	CodeRequestTooLong          = Code{"83000000000", "ERROR", "Request too long", srcDoc, "MEDIUM"}
	CodeUnknown                 = Code{"63000000012", "ERROR", "Unknown Error", srcDoc, "HIGH"}
	CodeDomainMissing           = Code{"53380042010", "ERROR", `Keyword "Domain" cannot be recognized`, srcDoc, "HIGH"}
	CodeDomainBad               = Code{"63310062007", "ERROR", `Inadmissible value for keyword "Domain"`, srcDoc, "HIGH"}
	CodeDomainAceMismatch       = Code{"53380062206", "ERROR", `Domain and Domain-Ace do not match`, srcDoc, "MEDIUM"}
	CodeDomainExists            = Code{"63310062004", "ERROR", "Domain already exists", srcDoc, "HIGH"}
	CodeDomainNotExist          = Code{"63300062009", "ERROR", "Domain doesn't exist", srcDoc, "HIGH"}
	CodeOtherProvider           = Code{"63300022003", "ERROR", "This domain is administered by another provider", srcDoc, "HIGH"}
	CodeInRedemption            = Code{"56310082011", "ERROR", `Domain "Status" is "redemptionPeriod"`, srcDoc, "HIGH"}
	CodeNotInRGP                = Code{"66310082014", "ERROR", "Domain is not in Redemption Grace Period", srcDoc, "HIGH"}
	CodeNserverRange            = Code{"53300102920", "ERROR", `Occurrences of keyword "Nserver" out of range [min: 2, max: 13]`, srcDoc, "HIGH"}
	CodeNserverDup              = Code{"63300062905", "ERROR", "Duplicate name server", srcDoc, "MEDIUM"}
	CodeGlueMissing             = Code{"53300102902", "ERROR", "Glue record (IP address) required for name server inside the domain", srcDoc, "MEDIUM"}
	CodePredelegationFailed     = Code{"33300102900", "WARNING", `The provided DNS data are not acceptable. Domain "Status" is "failed".`, srcDoc, "HIGH"}
	CodeStatusConnect           = Code{"53000080013", "INFO", `Domain "Status" is "connect"`, srcDoc, "MEDIUM"}
	CodeAuthInfoRemoved         = Code{"16330088732", "INFO", "An action determines the removal of the AuthInfo", srcDoc, "HIGH"}
	CodeTestEnv                 = Code{"13000000011", "INFO", "Request was processed in test environment - not valid in real world [testing platform]", srcDoc, "HIGH"}
	CodeContactNotExist         = Code{"53000060009", "ERROR", "At least one Contact does not exist", srcDoc, "HIGH"}
	CodeContactOtherProvider    = Code{"63200020603", "ERROR", "This Contact is administered by another provider", srcDoc, "HIGH"}
	CodeContactWrongType        = Code{"63300080700", "ERROR", `Contact with wrong value for "Type"`, srcDoc, "HIGH"}
	CodeContactDupRole          = Code{"63300060005", "ERROR", "Same contact used twice in one role", srcDoc, "HIGH"}
	CodeContactTooMany          = Code{"63300080013", "ERROR", "Too many contacts", srcDoc, "HIGH"}
	CodeContactTypeOnce         = Code{"63200040702", "ERROR", `Keyword "Type" must occur exactly once`, srcDoc, "HIGH"}
	CodeContactNameMissing      = Code{"63200040802", "ERROR", `Keyword "Name" cannot be recognized`, srcDoc, "HIGH"}
	CodeContactPostalMissing    = Code{"63200041102", "ERROR", `Keyword "PostalCode" cannot be recognized`, srcDoc, "HIGH"}
	CodeContactCityMissing      = Code{"63200041202", "ERROR", `Keyword "City" cannot be recognized`, srcDoc, "HIGH"}
	CodeContactCountryMissing   = Code{"63200041302", "ERROR", `Keyword "CountryCode" cannot be recognized`, srcDoc, "HIGH"}
	CodeContactTypeBad          = Code{"63200060702", "ERROR", `Inadmissible value for keyword "Type"`, srcDoc, "HIGH"}
	CodeContactCountryBad       = Code{"63200061302", "ERROR", `Inadmissible value for keyword "CountryCode"`, srcDoc, "HIGH"}
	CodeContactEmailBad         = Code{"63200061603", "ERROR", `Inadmissible value for keyword "Email"`, srcDoc, "HIGH"}
	CodeRecursiveBad            = Code{"63450063902", "ERROR", `Inadmissible value for keyword "Recursive"`, srcDoc, "HIGH"}
	CodeMockHandlePrefix        = Code{"99000000001", "ERROR", "Handle must start with the RegAcc id" + mockSfx, srcMock, "LOW"}
	CodeMockHandleExists        = Code{"99000000002", "ERROR", "Contact handle already exists" + mockSfx, srcMock, "LOW"}
	CodeMockNoHolder            = Code{"99000000003", "ERROR", "At least one holder is required" + mockSfx, srcMock, "LOW"}
	CodeMockHolderMismatch      = Code{"99000000004", "ERROR", "Holder does not match the registered holder, use CHHOLDER" + mockSfx, srcMock, "LOW"}
	CodeMockHolderTooMany       = Code{"99000000005", "ERROR", "Too many holders (1-5)" + mockSfx, srcMock, "LOW"}
	CodeMockUnsupportedAction   = Code{"99000000006", "ERROR", "Action is not supported by the stateful mock" + mockSfx, srcMock, "LOW"}
	CodeQueueTypeBad            = Code{"63600063502", "ERROR", `Inadmissible MsgType`, "DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table", "HIGH"}
	CodeQueueNotOldest          = Code{"63650063607", "ERROR", `This message is not the oldest`, "DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table", "HIGH"}
	CodeQueueMsgIDUnknown       = Code{"63650063609", "ERROR", `MsgId does not exist`, "DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table", "HIGH"}
	CodeQueueMsgIDMissing       = Code{"63650043610", "ERROR", `Keyword MsgId cannot be recognized`, "DENIC-29 handbook, QUEUE-READ/QUEUE-DELETE error table", "HIGH"}
	CodeAuthInfoHashOnce        = Code{"63391048502", "ERROR", `AuthInfoHash must appear once`, srcDoc, "HIGH"}
	CodeAuthInfoExpireOnce      = Code{"63391048602", "ERROR", `AuthInfoExpire must appear once`, srcDoc, "HIGH"}
	CodeAuthInfoHashBad         = Code{"63391068503", "ERROR", `AuthInfoHash invalid format`, srcDoc, "HIGH"}
	CodeAuthInfoExpireBad       = Code{"63391068603", "ERROR", `AuthInfoExpire invalid format`, srcDoc, "HIGH"}
	CodeAuthInfo1Exists         = Code{"63391068704", "ERROR", `AuthInfo1 already exists`, srcDoc, "HIGH"}
	CodeAuthInfo2Exists         = Code{"63393068704", "ERROR", `AuthInfo2 already exists`, srcDoc, "HIGH"}
	CodeAuthInfoMismatch        = Code{"63370088701", "ERROR", `AuthInfo does not match`, srcDoc, "HIGH"}
	CodeAuthInfoMissing         = Code{"63370048700", "ERROR", `Keyword AuthInfo cannot be recognized`, srcDoc, "HIGH"}
	CodeAuthInfo2NotExist       = Code{"56000088709", "ERROR", `Specified AuthInfo2 does not exist`, srcDoc, "HIGH"}
	CodeOwnDomain               = Code{"63380063209", "ERROR", `Illegal operation on own domain`, srcDoc, "HIGH"}
	CodeChprovDataMissing       = Code{"53370080005", "ERROR", `Required change provider request data is missing`, srcDoc, "HIGH"}
	CodeDnskeyFormat            = Code{"66300068803", "ERROR", `Dnskey invalid format`, srcDoc, "HIGH"}
	CodeDnskeyInvalid           = Code{"66300068807", "ERROR", `"Dnskey" invalid`, srcDoc, "HIGH"}
	CodeDnskeySEP               = Code{"46000108827", "WARNING", `Secure Entry Point flag should be set in DNSKEY`, srcDoc, "HIGH"}
	CodeMockAuthInfoExpireRange = Code{"99000000007", "ERROR", "AuthInfo1 expiry must be within 1..30 days" + mockSfx, srcMock, "LOW"}
	CodeMockTransitFailed       = Code{"99000000008", "ERROR", "TRANSIT is not possible for a failed domain" + mockSfx, srcMock, "LOW"}
	CodeMockTransitAlready      = Code{"99000000009", "ERROR", "Domain is already administered by DENIC, operation not allowed" + mockSfx, srcMock, "LOW"}
)

// Codes lists every code in doc order.
var Codes = []Code{
	CodeLoginFirst,
	CodeUnauthorized,
	CodeBadKV,
	CodeActionMissing,
	CodeActionBad,
	CodeVersionMissing,
	CodeVersionBad,
	CodeBadChars,
	CodeValueTooLong,
	CodeRequestTooLong,
	CodeUnknown,
	CodeDomainMissing,
	CodeDomainBad,
	CodeDomainAceMismatch,
	CodeDomainExists,
	CodeDomainNotExist,
	CodeOtherProvider,
	CodeInRedemption,
	CodeNotInRGP,
	CodeNserverRange,
	CodeNserverDup,
	CodeGlueMissing,
	CodePredelegationFailed,
	CodeStatusConnect,
	CodeAuthInfoRemoved,
	CodeTestEnv,
	CodeContactNotExist,
	CodeContactOtherProvider,
	CodeContactWrongType,
	CodeContactDupRole,
	CodeContactTooMany,
	CodeContactTypeOnce,
	CodeContactNameMissing,
	CodeContactPostalMissing,
	CodeContactCityMissing,
	CodeContactCountryMissing,
	CodeContactTypeBad,
	CodeContactCountryBad,
	CodeContactEmailBad,
	CodeRecursiveBad,
	CodeMockHandlePrefix,
	CodeMockHandleExists,
	CodeMockNoHolder,
	CodeMockHolderMismatch,
	CodeMockHolderTooMany,
	CodeMockUnsupportedAction,
	CodeQueueTypeBad,
	CodeQueueNotOldest,
	CodeQueueMsgIDUnknown,
	CodeQueueMsgIDMissing,
	CodeAuthInfoHashOnce,
	CodeAuthInfoExpireOnce,
	CodeAuthInfoHashBad,
	CodeAuthInfoExpireBad,
	CodeAuthInfo1Exists,
	CodeAuthInfo2Exists,
	CodeAuthInfoMismatch,
	CodeAuthInfoMissing,
	CodeAuthInfo2NotExist,
	CodeOwnDomain,
	CodeChprovDataMissing,
	CodeDnskeyFormat,
	CodeDnskeyInvalid,
	CodeDnskeySEP,
	CodeMockAuthInfoExpireRange,
	CodeMockTransitFailed,
	CodeMockTransitAlready,
}

// LedgerMarkdown renders the ledger as a markdown table.
func LedgerMarkdown() string {
	var b strings.Builder
	b.WriteString("| ID | Key | Text | Source | Confidence |\n")
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, c := range Codes {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", c.ID, c.Key,
			strings.ReplaceAll(c.Text, "|", "\\|"), c.Source, c.Confidence)
	}
	return b.String()
}
