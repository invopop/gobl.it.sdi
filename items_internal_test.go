package fatturapa

import (
	"testing"
	"time"
	"unicode/utf8"

	sdi "github.com/invopop/gobl.it.sdi/addon"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cal"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/tax"
	"github.com/stretchr/testify/assert"
)

func TestFindRiferimentoNormativo(t *testing.T) {
	inv2026 := invoiceIssuedOn(cal.MakeDate(2026, time.December, 31))
	inv2027 := invoiceIssuedOn(cal.MakeDate(2027, time.January, 1))

	// RiferimentoNormativo is a String100LatinType in the FatturaPA schema.
	t.Run("fits the schema limit for every exemption code and date", func(t *testing.T) {
		def := tax.ExtensionForKey(sdi.ExtKeyExempt)
		for _, inv := range []*bill.Invoice{inv2026, inv2027} {
			for _, c := range def.Values {
				ref := findRiferimentoNormativo(inv, exemptExt(c.Code))
				assert.NotEmpty(t, ref, c.Code)
				assert.LessOrEqual(t, utf8.RuneCountInString(ref), 100, "%s: %s", c.Code, ref)
			}
		}
	})

	t.Run("cites DPR 633/72 before 2027", func(t *testing.T) {
		assert.Equal(t, "Escluse ex. art. 15 del D.P.R. 633/1972", findRiferimentoNormativo(inv2026, exemptExt("N1")))
		assert.Equal(t, "Non soggette ex artt. da 7 a 7-septies del D.P.R. 633/72", findRiferimentoNormativo(inv2026, exemptExt("N2.1")))
		assert.Equal(t, "Non imponibili - cessioni intracomunitarie", findRiferimentoNormativo(inv2026, exemptExt("N3.2")))
		assert.Equal(t, "IVA assolta in altro stato UE ex art. 7-octies lett. a, b, art. 74-sexies DPR 633/72", findRiferimentoNormativo(inv2026, exemptExt("N7")))
	})

	t.Run("cites D.Lgs. 10/2026 from 2027", func(t *testing.T) {
		assert.Equal(t, "Escluse ex art. 29 del D.Lgs. 10/2026", findRiferimentoNormativo(inv2027, exemptExt("N1")))
		assert.Equal(t, "Non soggette ad IVA ai sensi dell'art. 2, comma 1, art. 15, artt. 17-20, art. 22 D.Lgs. 10/2026", findRiferimentoNormativo(inv2027, exemptExt("N2.1")))
		assert.Equal(t, "Non imponibili - cessioni intraunionali", findRiferimentoNormativo(inv2027, exemptExt("N3.2")))
		assert.Equal(t, "Non imponibili - cessioni verso San Marino (art. 50 del D.Lgs. 10/2026)", findRiferimentoNormativo(inv2027, exemptExt("N3.3")))
		assert.Equal(t, "Non imponibili - dichiarazioni d'intento (artt. 45, c.1, lett. d), 46 e 47 D.Lgs. 10/2026)", findRiferimentoNormativo(inv2027, exemptExt("N3.5")))
		assert.Equal(t, "Non imponibili - altre operazioni fuori plafond (artt. 48, 49, 50 e 52 D.Lgs. 10/2026)", findRiferimentoNormativo(inv2027, exemptExt("N3.6")))
		assert.Equal(t, "Regime del margine/IVA non esposta in fattura (artt. 143-148 del D.Lgs. 10/2026)", findRiferimentoNormativo(inv2027, exemptExt("N5")))
		assert.Equal(t, "Inversione contabile - cessione di oro e argento e oreficeria usata (art. 64, c.5, D.Lgs. 10/2026)", findRiferimentoNormativo(inv2027, exemptExt("N6.2")))
		assert.Equal(t, "IVA assolta in altro Stato UE e regimi OSS/IOSS (art. 23 e artt. 149-151 D.Lgs. 10/2026)", findRiferimentoNormativo(inv2027, exemptExt("N7")))
	})

	t.Run("keeps the description of codes the new law did not change", func(t *testing.T) {
		assert.Equal(t, "Non soggette - altri casi", findRiferimentoNormativo(inv2027, exemptExt("N2.2")))
	})

	t.Run("prefers a VAT tax note with the same code", func(t *testing.T) {
		inv := invoiceIssuedOn(cal.MakeDate(2027, time.March, 1))
		inv.Tax = &bill.Tax{Notes: []*tax.Note{
			{Category: tax.CategoryVAT, Text: "Note for N3.1", Ext: exemptExt("N3.1")},
			{Category: tax.CategoryVAT, Text: "Note for N2.1", Ext: exemptExt("N2.1")},
		}}
		assert.Equal(t, "Note for N2.1", findRiferimentoNormativo(inv, exemptExt("N2.1")))
		assert.Equal(t, "Escluse ex art. 29 del D.Lgs. 10/2026", findRiferimentoNormativo(inv, exemptExt("N1")))
	})

	t.Run("ignores notes for other categories or without text", func(t *testing.T) {
		inv := invoiceIssuedOn(cal.MakeDate(2026, time.March, 1))
		inv.Tax = &bill.Tax{Notes: []*tax.Note{
			{Category: "IRPEF", Text: "Wrong category", Ext: exemptExt("N4")},
			{Category: tax.CategoryVAT, Ext: exemptExt("N4")},
		}}
		assert.Equal(t, "Esenti", findRiferimentoNormativo(inv, exemptExt("N4")))
	})

	t.Run("is empty without an exemption code", func(t *testing.T) {
		assert.Empty(t, findRiferimentoNormativo(inv2027, tax.Extensions{}))
	})
}

func TestRiferimentoTestoReverseCharge(t *testing.T) {
	assert.Equal(t, "Inversione contabile - art. 21 c.6 bis lett. a) DPR 633/72",
		riferimentoTestoReverseCharge(invoiceIssuedOn(cal.MakeDate(2026, time.December, 31))))
	assert.Equal(t, "Inversione contabile - art. 72 c.7 lett. a) D.Lgs. 10/2026",
		riferimentoTestoReverseCharge(invoiceIssuedOn(cal.MakeDate(2027, time.January, 1))))
	// RiferimentoTesto is a String60LatinType in the FatturaPA schema.
	assert.LessOrEqual(t, utf8.RuneCountInString(riferimentoTestoINVCONT2027), 60)
}

func invoiceIssuedOn(d cal.Date) *bill.Invoice {
	return &bill.Invoice{IssueDate: d}
}

func exemptExt(code cbc.Code) tax.Extensions {
	return tax.MakeExtensions().Set(sdi.ExtKeyExempt, code)
}
