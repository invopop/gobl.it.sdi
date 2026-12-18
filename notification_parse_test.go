package fatturapa_test

import (
	"os"
	"path/filepath"
	"testing"

	fatturapa "github.com/invopop/gobl.it.sdi"
	sdi "github.com/invopop/gobl.it.sdi/addon"
	"github.com/invopop/gobl.it.sdi/test"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/l10n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseTestNotification(t *testing.T, name string) *bill.Status {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(test.GetDataPath(test.PathNotifications), name))
	require.NoError(t, err)

	st, err := fatturapa.ParseNotification(data)
	require.NoError(t, err)
	require.Len(t, st.Lines, 1)

	return st
}

// esitoNotification is a Notifica Esito whose EsitoCommittente holds the
// given elements after its IdentificativoSdI.
func esitoNotification(esito string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<types:NotificaEsito xmlns:types="http://www.fatturapa.gov.it/sdi/messaggi/v1.0" versione="1.0">
  <IdentificativoSdI>111</IdentificativoSdI>
  <NomeFile>IT01234567890_11111.xml.p7m</NomeFile>
  <EsitoCommittente versione="1.0">
    <IdentificativoSdI>111</IdentificativoSdI>
    ` + esito + `
  </EsitoCommittente>
  <MessageId>123456</MessageId>
</types:NotificaEsito>`)
}

func TestParseNotification(t *testing.T) {
	t.Run("reads the code of each official notification", func(t *testing.T) {
		tests := []struct {
			file      string
			code      cbc.Code
			messageID cbc.Code
		}{
			{"IT01234567890_11111_RC_001.xml", "RC", "123456"},
			{"IT01234567890_11111_NS_001.xml", "NS", "123456"},
			{"IT01234567890_11111_MC_001.xml", "MC", "123456"},
			{"IT01234567890_11111_AT_001.xml", "AT", "123456"},
			{"IT01234567890_11111_DT_001.xml", "DT", "123456"},
			{"IT01234567890_11111_NE_001.xml", "EC01", "123456"},
			{"ITHVQWPH73P42H501Y_00022_RC_001.xml", "RC", "1413855"},
			{"ITHVQWPH73P42H501Y_00022_NS_001.xml", "NS", "1413856"},
			{"ITHVQWPH73P42H501Y_00022_MC_001.xml", "MC", "1413857"},
		}
		for _, tc := range tests {
			t.Run(tc.file, func(t *testing.T) {
				st := parseTestNotification(t, tc.file)

				assert.Equal(t, tc.messageID, st.Code)
				assert.Contains(t, st.GetAddons(), sdi.V1)
				assert.Equal(t, l10n.TaxCountryCode("IT"), st.GetRegime())
				assert.Equal(t, tc.code, st.Lines[0].Ext.Get(sdi.ExtKeyNotification))
				assert.Empty(t, st.Type, "the addon derives the type")
				assert.Empty(t, st.Lines[0].Key, "the addon derives the key")
			})
		}
	})

	t.Run("turns each scarto error into a reason with its fault", func(t *testing.T) {
		tests := []struct {
			file        string
			code        cbc.Code
			description string
		}{
			{"IT01234567890_11111_NS_001.xml", "00100", "Certificato di firma scaduto"},
			{"ITHVQWPH73P42H501Y_00022_NS_001.xml", "00002", "Nome file duplicato"},
		}
		for _, tc := range tests {
			t.Run(tc.file, func(t *testing.T) {
				st := parseTestNotification(t, tc.file)

				require.Len(t, st.Lines[0].Reasons, 1)
				r := st.Lines[0].Reasons[0]
				assert.Equal(t, tc.description, r.Description)
				require.Len(t, r.Faults, 1)
				assert.Equal(t, tc.code, r.Faults[0].Code)
				assert.Equal(t, tc.description, r.Faults[0].Message)
				assert.Empty(t, r.Key, "the addon derives the reason key")
			})
		}
	})

	t.Run("turns every error of a scarto into its own reason, in order", func(t *testing.T) {
		st, err := fatturapa.ParseNotification([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<types:NotificaScarto xmlns:types="http://www.fatturapa.gov.it/sdi/messaggi/v1.0" versione="1.0">
  <IdentificativoSdI>111</IdentificativoSdI>
  <NomeFile>IT01234567890_11111.xml.p7m</NomeFile>
  <DataOraRicezione>2013-06-06T12:00:00Z</DataOraRicezione>
  <ListaErrori>
    <Errore><Codice>00404</Codice><Descrizione>Fattura duplicata</Descrizione></Errore>
    <Errore><Codice>00417</Codice><Descrizione>Identificativo fiscale non valido</Descrizione></Errore>
  </ListaErrori>
  <MessageId>123456</MessageId>
</types:NotificaScarto>`))
		require.NoError(t, err)

		require.Len(t, st.Lines, 1)
		reasons := st.Lines[0].Reasons
		require.Len(t, reasons, 2)
		assert.Equal(t, "Fattura duplicata", reasons[0].Description)
		require.Len(t, reasons[0].Faults, 1)
		assert.Equal(t, cbc.Code("00404"), reasons[0].Faults[0].Code)
		assert.Equal(t, "Identificativo fiscale non valido", reasons[1].Description)
		require.Len(t, reasons[1].Faults, 1)
		assert.Equal(t, cbc.Code("00417"), reasons[1].Faults[0].Code)
	})

	t.Run("keeps the description of a failed delivery", func(t *testing.T) {
		tests := []struct {
			file        string
			description string
		}{
			{"IT01234567890_11111_MC_001.xml", "Notifica di esempio"},
			{"ITHVQWPH73P42H501Y_00022_MC_001.xml", "Non è stato possibile recapitare la fattura/e al destinatario"},
		}
		for _, tc := range tests {
			t.Run(tc.file, func(t *testing.T) {
				st := parseTestNotification(t, tc.file)

				require.Len(t, st.Lines[0].Reasons, 1)
				assert.Contains(t, st.Lines[0].Reasons[0].Description, tc.description)
				assert.Empty(t, st.Lines[0].Reasons[0].Faults)
			})
		}
	})

	t.Run("gives no reason to a failed delivery without a description", func(t *testing.T) {
		st, err := fatturapa.ParseNotification([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<types:NotificaMancataConsegna xmlns:types="http://www.fatturapa.gov.it/sdi/messaggi/v1.0" versione="1.0">
  <IdentificativoSdI>111</IdentificativoSdI>
  <NomeFile>IT01234567890_11111.xml.p7m</NomeFile>
  <DataOraRicezione>2013-06-06T12:00:00</DataOraRicezione>
  <MessageId>123456</MessageId>
</types:NotificaMancataConsegna>`))
		require.NoError(t, err)

		require.Len(t, st.Lines, 1)
		assert.Equal(t, cbc.Code("MC"), st.Lines[0].Ext.Get(sdi.ExtKeyNotification))
		assert.Empty(t, st.Lines[0].Reasons)
	})

	t.Run("gives no reasons to RC, AT, DT or EC01, even with a description in the XML", func(t *testing.T) {
		for _, file := range []string{
			"IT01234567890_11111_RC_001.xml",
			"IT01234567890_11111_AT_001.xml",
			"IT01234567890_11111_DT_001.xml",
			"IT01234567890_11111_NE_001.xml",
			"ITHVQWPH73P42H501Y_00022_RC_001.xml",
		} {
			t.Run(file, func(t *testing.T) {
				st := parseTestNotification(t, file)

				assert.Empty(t, st.Lines[0].Reasons)
			})
		}
	})

	t.Run("reads a refusal with the buyer's text as its reason", func(t *testing.T) {
		st, err := fatturapa.ParseNotification(esitoNotification(
			`<Esito>EC02</Esito><Descrizione>Importo non corretto</Descrizione>`,
		))
		require.NoError(t, err)

		require.Len(t, st.Lines, 1)
		assert.Equal(t, cbc.Code("EC02"), st.Lines[0].Ext.Get(sdi.ExtKeyNotification))
		require.Len(t, st.Lines[0].Reasons, 1)
		assert.Equal(t, "Importo non corretto", st.Lines[0].Reasons[0].Description)
		assert.Empty(t, st.Lines[0].Reasons[0].Faults)
	})

	t.Run("keeps a reason for a refusal without text", func(t *testing.T) {
		st, err := fatturapa.ParseNotification(esitoNotification(`<Esito>EC02</Esito>`))
		require.NoError(t, err)

		require.Len(t, st.Lines, 1)
		require.Len(t, st.Lines[0].Reasons, 1)
		assert.Empty(t, st.Lines[0].Reasons[0].Description)
	})

	t.Run("leaves the code and reasons out when the esito is unknown or missing", func(t *testing.T) {
		tests := map[string]string{
			"unknown": `<Esito>EC99</Esito><Descrizione>Esito non previsto</Descrizione>`,
			"missing": ``,
		}
		for name, esito := range tests {
			t.Run(name, func(t *testing.T) {
				st, err := fatturapa.ParseNotification(esitoNotification(esito))
				require.NoError(t, err)

				assert.Equal(t, cbc.Code("123456"), st.Code)
				require.Len(t, st.Lines, 1)
				assert.False(t, st.Lines[0].Ext.Has(sdi.ExtKeyNotification))
				assert.Empty(t, st.Lines[0].Reasons)
			})
		}
	})

	t.Run("reads a root without a namespace", func(t *testing.T) {
		st, err := fatturapa.ParseNotification([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<NotificaScarto>
  <IdentificativoSdI>111</IdentificativoSdI>
  <ListaErrori><Errore><Codice>00404</Codice><Descrizione>Fattura duplicata</Descrizione></Errore></ListaErrori>
  <MessageId>123456</MessageId>
</NotificaScarto>`))
		require.NoError(t, err)

		require.Len(t, st.Lines, 1)
		assert.Equal(t, cbc.Code("NS"), st.Lines[0].Ext.Get(sdi.ExtKeyNotification))
		require.Len(t, st.Lines[0].Reasons, 1)
		require.Len(t, st.Lines[0].Reasons[0].Faults, 1)
		assert.Equal(t, cbc.Code("00404"), st.Lines[0].Reasons[0].Faults[0].Code)
	})

	t.Run("rejects a root that is not a notification to the sender", func(t *testing.T) {
		_, err := fatturapa.ParseNotification([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<types:MetadatiInvioFile xmlns:types="http://www.fatturapa.gov.it/sdi/messaggi/v1.0" versione="1.0">
  <IdentificativoSdI>111</IdentificativoSdI>
  <MessageId>123456</MessageId>
</types:MetadatiInvioFile>`))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "MetadatiInvioFile")
	})

	t.Run("rejects malformed XML", func(t *testing.T) {
		_, err := fatturapa.ParseNotification([]byte(`<NotificaScarto><MessageId>1</MessageId>`))
		assert.Error(t, err)
	})
}

func TestParseNotificationCalculation(t *testing.T) {
	t.Run("a delivery receipt calculates as acknowledged", func(t *testing.T) {
		st := parseTestNotification(t, "ITHVQWPH73P42H501Y_00022_RC_001.xml")
		require.NoError(t, st.Calculate())

		assert.Equal(t, bill.StatusTypeUpdate, st.Type)
		assert.Equal(t, bill.StatusLineAcknowledged, st.Lines[0].Key)
	})

	t.Run("a refusal calculates as rejected with keyed reasons", func(t *testing.T) {
		st, err := fatturapa.ParseNotification(esitoNotification(
			`<Esito>EC02</Esito><Descrizione>Importo non corretto</Descrizione>`,
		))
		require.NoError(t, err)
		require.NoError(t, st.Calculate())

		assert.Equal(t, bill.StatusTypeResponse, st.Type)
		assert.Equal(t, bill.StatusLineRejected, st.Lines[0].Key)
		assert.Equal(t, bill.ReasonKeyOther, st.Lines[0].Reasons[0].Key)
	})

	t.Run("a failed delivery to a public administration calculates as processing once the format is set", func(t *testing.T) {
		st := parseTestNotification(t, "IT01234567890_11111_MC_001.xml")
		st.Lines[0].Ext = st.Lines[0].Ext.Set(sdi.ExtKeyFormat, "FPA12")
		require.NoError(t, st.Calculate())

		assert.Equal(t, bill.StatusLineProcessing, st.Lines[0].Key)
	})
}
