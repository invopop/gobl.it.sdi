package fatturapa

import (
	"encoding/xml"
	"fmt"

	sdi "github.com/invopop/gobl.it.sdi/addon"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/tax"
)

// notificationCodes holds the it-sdi-notification code of every SDI notification
// root in either schema except NotificaEsito, whose code is the outcome it carries.
var notificationCodes = map[string]cbc.Code{
	"RicevutaConsegna":                "RC",
	"NotificaScarto":                  "NS",
	"RicevutaScarto":                  "NS",
	"NotificaMancataConsegna":         "MC",
	"RicevutaImpossibilitaRecapito":   "MC",
	"AttestazioneTrasmissioneFattura": "AT",
	"NotificaDecorrenzaTermini":       "DT",
}

// notification holds the elements read from any SDI notification; each root
// fills only its own.
type notification struct {
	XMLName     xml.Name
	MessageID   string              `xml:"MessageId"`
	Errors      []notificationError `xml:"ListaErrori>Errore"`
	Description string              `xml:"Descrizione"`
	Outcome     notificationOutcome `xml:"EsitoCommittente"`
}

type notificationError struct {
	Code        string `xml:"Codice"`
	Description string `xml:"Descrizione"`
}

type notificationOutcome struct {
	Code        string `xml:"Esito"`
	Description string `xml:"Descrizione"`
}

// ParseNotification reads an SDI notification into a status with its message
// ID, its it-sdi-notification code and its reasons, leaving the type and keys
// to the it-sdi addon. A failed delivery (MC) gets its key only once the caller
// sets it-sdi-format on its line.
func ParseNotification(data []byte) (*bill.Status, error) {
	doc, err := convertToUTF8(data)
	if err != nil {
		return nil, fmt.Errorf("convert encoding: %w", err)
	}

	n := new(notification)
	if err := xml.Unmarshal(doc, n); err != nil {
		return nil, fmt.Errorf("unmarshal notification: %w", err)
	}

	code, err := notificationCode(n)
	if err != nil {
		return nil, err
	}

	line := &bill.StatusLine{
		Reasons: notificationReasons(code, n),
	}
	if code != cbc.CodeEmpty {
		line.Ext = tax.ExtensionsOf(cbc.CodeMap{sdi.ExtKeyNotification: code})
	}

	st := &bill.Status{
		Addons: tax.WithAddons(sdi.V1),
		Code:   cbc.Code(n.MessageID),
		Lines:  []*bill.StatusLine{line},
	}
	st.SetRegime("IT")

	return st, nil
}

// notificationCode returns an empty code for a Notifica Esito whose outcome is
// missing or unknown, so the caller decides how to report it.
func notificationCode(n *notification) (cbc.Code, error) {
	if n.XMLName.Local == "NotificaEsito" {
		switch outcome := cbc.Code(n.Outcome.Code); outcome {
		case "EC01", "EC02":
			return outcome, nil
		}
		return cbc.CodeEmpty, nil
	}

	code, ok := notificationCodes[n.XMLName.Local]
	if !ok {
		return cbc.CodeEmpty, fmt.Errorf("unsupported notification root %q", n.XMLName.Local)
	}
	return code, nil
}

func notificationReasons(code cbc.Code, n *notification) []*bill.Reason {
	switch code {
	case "NS":
		reasons := make([]*bill.Reason, 0, len(n.Errors))
		for _, e := range n.Errors {
			reasons = append(reasons, &bill.Reason{
				Description: e.Description,
				Faults: []*bill.Fault{{
					Code:    cbc.Code(e.Code),
					Message: e.Description,
				}},
			})
		}
		return reasons
	case "MC":
		if n.Description == "" {
			return nil
		}
		return []*bill.Reason{{Description: n.Description}}
	case "EC02":
		return []*bill.Reason{{Description: n.Outcome.Description}}
	}
	return nil
}
