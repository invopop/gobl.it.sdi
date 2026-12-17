package fatturapa

import (
	"time"

	sdi "github.com/invopop/gobl.it.sdi/addon"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cal"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/i18n"
	"github.com/invopop/gobl/tax"
)

// legalReferences2027From is the first issue date that cites D.Lgs. 10/2026
// (Testo unico IVA), which replaces DPR 633/72 from 1 January 2027. The
// texts follow the FatturaPA technical specifications v1.10.
var legalReferences2027From = cal.MakeDate(2027, time.January, 1)

// legalReferences2027 holds the v1.10 RiferimentoNormativo texts for the
// exemption codes whose description v1.10 changes. Other codes keep the
// addon's description. The field is a String100LatinType, so N3.5, N3.6,
// N6.2 and N7 are short forms of the official texts.
var legalReferences2027 = map[cbc.Code]string{
	"N1":   "Escluse ex art. 29 del D.Lgs. 10/2026",
	"N2.1": "Non soggette ad IVA ai sensi dell'art. 2, comma 1, art. 15, artt. 17-20, art. 22 D.Lgs. 10/2026",
	"N3.2": "Non imponibili - cessioni intraunionali",
	"N3.3": "Non imponibili - cessioni verso San Marino (art. 50 del D.Lgs. 10/2026)",
	"N3.5": "Non imponibili - dichiarazioni d'intento (artt. 45, c.1, lett. d), 46 e 47 D.Lgs. 10/2026)",
	"N3.6": "Non imponibili - altre operazioni fuori plafond (artt. 48, 49, 50 e 52 D.Lgs. 10/2026)",
	"N5":   "Regime del margine/IVA non esposta in fattura (artt. 143-148 del D.Lgs. 10/2026)",
	"N6.2": "Inversione contabile - cessione di oro e argento e oreficeria usata (art. 64, c.5, D.Lgs. 10/2026)",
	"N7":   "IVA assolta in altro Stato UE e regimi OSS/IOSS (art. 23 e artt. 149-151 D.Lgs. 10/2026)",
}

// RiferimentoTesto texts for the INVCONT block on reverse charge lines.
// The field is a String60LatinType.
const (
	riferimentoTestoINVCONT     = "Inversione contabile - art. 21 c.6 bis lett. a) DPR 633/72"
	riferimentoTestoINVCONT2027 = "Inversione contabile - art. 72 c.7 lett. a) D.Lgs. 10/2026"
)

// citesLaw2027 reports whether the invoice must cite D.Lgs. 10/2026.
func citesLaw2027(inv *bill.Invoice) bool {
	return inv != nil && !inv.IssueDate.Before(legalReferences2027From.Date)
}

// findRiferimentoNormativo returns the text of the law that justifies the
// exemption code in ext (it-sdi-exempt, such as N2.1). It looks in order for:
//
//  1. the text of a VAT tax note on the invoice with the same exemption code,
//     so customers can write their own reference;
//  2. for invoices issued from 1 January 2027, the code's text citing
//     D.Lgs. 10/2026, if it has one (N1, N2.1, N3.2, N3.3, N3.5, N3.6,
//     N5, N6.2 and N7);
//  3. the code's Italian description in the addon.
//
// It returns an empty string when ext has no exemption code.
func findRiferimentoNormativo(inv *bill.Invoice, ext tax.Extensions) string {
	nature := cbc.Code(exemptExtensionCode(ext))
	if nature == cbc.CodeEmpty {
		return ""
	}
	if note := findExemptNote(inv, nature); note != nil {
		return note.Text
	}
	if citesLaw2027(inv) {
		if ref, ok := legalReferences2027[nature]; ok {
			return ref
		}
	}
	def := tax.ExtensionForKey(sdi.ExtKeyExempt)
	for _, c := range def.Values {
		if c.Code == nature {
			return c.Name[i18n.IT]
		}
	}
	return ""
}

// findExemptNote returns the invoice's VAT tax note for the exemption code.
func findExemptNote(inv *bill.Invoice, nature cbc.Code) *tax.Note {
	if inv == nil || inv.Tax == nil {
		return nil
	}
	for _, n := range inv.Tax.Notes {
		if n == nil || n.Category != tax.CategoryVAT || n.Text == "" {
			continue
		}
		if n.Ext.Get(sdi.ExtKeyExempt) == nature {
			return n
		}
	}
	return nil
}

// riferimentoTestoReverseCharge gives the INVCONT text for the issue date.
func riferimentoTestoReverseCharge(inv *bill.Invoice) string {
	if citesLaw2027(inv) {
		return riferimentoTestoINVCONT2027
	}
	return riferimentoTestoINVCONT
}
