package sdi

import (
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/currency"
	"github.com/invopop/gobl/org"
	"github.com/invopop/gobl/regimes/it"
	"github.com/invopop/gobl/rules"
	"github.com/invopop/gobl/rules/is"
	"github.com/invopop/gobl/tax"
)

// partyHasTaxIDCode is reused by the invoice guards below.
var partyHasTaxIDCode = org.PartyHasTaxIDCode()

// string20 matches FatturaPA's String20Type: up to 20 Basic Latin characters.
var string20 = regexp.MustCompile(`^[[:ascii:]]{0,20}$`)

// basicLatin matches the Basic Latin characters an XML document can carry:
// printable ASCII, plus the tab and line breaks a normalizedString turns into
// spaces. GOBL already strips other control characters from the fields it
// normalizes, but not from meta values such as the unit label.
const basicLatin = `[\t\n\r\x20-\x7E]`

// string10 matches FatturaPA's String10Type: 1 to 10 Basic Latin characters.
var string10 = regexp.MustCompile(`^` + basicLatin + `{1,10}$`)

// MetaKeyUnitLabel is the item meta key that holds a supplier's UnitaMisura
// when GOBL has no unit for it. The FatturaPA conversion writes it back as
// UnitaMisura, so it must fit that field.
const MetaKeyUnitLabel cbc.Key = "unit-label"

func normalizeInvoice(inv *bill.Invoice) {
	normalizeSupplier(inv.Supplier)
	normalizeIssuerType(inv)
	normalizeSplitPayment(inv)
}

// normalizeIssuerType sets TZ when the invoice names a third-party issuer and
// no issuer type is set.
func normalizeIssuerType(inv *bill.Invoice) {
	if inv.Tax.GetExt(ExtKeyIssuerType) != "" || inv.Ordering == nil || inv.Ordering.Issuer == nil {
		return
	}
	inv.Tax = inv.Tax.MergeExtensions(tax.ExtensionsOf(cbc.CodeMap{
		ExtKeyIssuerType: ExtCodeIssuerTypeThirdParty,
	}))
}

func normalizeSupplier(party *org.Party) {
	if party == nil {
		return
	}
	if party.Ext.Get(ExtKeyFiscalRegime) == "" {
		// Ordinary regime is default
		party.Ext = party.Ext.Set(ExtKeyFiscalRegime, "RF01")
	}

	// Normalize Italian supplier telephone numbers by stripping '+39' prefix
	if isItalianParty(party) && len(party.Telephones) > 0 {
		for _, tel := range party.Telephones {
			if tel != nil && len(tel.Number) >= 3 && tel.Number[:3] == "+39" {
				tel.Number = tel.Number[3:]
			}
		}
	}
}

func billInvoiceRules() *rules.Set {
	return rules.For(new(bill.Invoice),
		rules.Assert("22", "invoice must be in EUR or provide exchange rate for conversion", currency.CanConvertTo(currency.EUR)),
		rules.Assert("44", "invoice number (series and code) must be 20 ASCII characters or fewer",
			is.Func("invoice number fits", invoiceNumberFits),
		),
		rules.Field("tax",
			rules.Assert("01", "tax is required", is.Present),
			rules.Field("ext",
				rules.Assert("02",
					fmt.Sprintf("tax requires '%s' and '%s' extensions", ExtKeyDocumentType, ExtKeyFormat),
					tax.ExtensionsRequire(
						ExtKeyFormat,
						ExtKeyDocumentType,
					),
				),
			),
		),
		rules.Field("supplier",
			rules.Field("name",
				rules.Assert("03", "supplier name must use Latin-1 characters",
					is.FuncError("latin1", validateLatin1String),
				),
			),
			rules.Assert("58", "supplier name must be at most 80 characters",
				is.Func("name length", partyNameFits),
			),
			rules.Assert("61", "supplier person given name and surname must be at most 60 characters each",
				is.Func("person name length", partyPersonNameFits),
			),
			rules.Field("addresses",
				rules.Assert("04", "supplier addresses are required", is.Present),
			),
			rules.Field("ext",
				rules.Assert("05",
					fmt.Sprintf("supplier requires '%s' extension", ExtKeyFiscalRegime),
					tax.ExtensionsRequire(ExtKeyFiscalRegime),
				),
			),
			rules.Field("registration",
				rules.Field("entry",
					rules.Assert("06", "supplier registration entry is required when registration is present",
						is.Present,
					),
					rules.Assert("47", "supplier registration entry must be 20 ASCII characters or fewer",
						is.MatchesRegexp(string20),
					),
				),
				rules.Field("office",
					rules.Assert("07", "supplier registration office is required when registration is present",
						is.Present,
					),
				),
			),
		),
		rules.When(is.Func("supplier is Italian", invoiceSupplierIsItalian),
			rules.Field("supplier",
				rules.Field("telephones",
					rules.Each(
						rules.Field("num",
							rules.Assert("08", "Italian telephone number length must be between 5 and 12",
								is.Length(5, 12),
							),
						),
					),
				),
			),
		),
		rules.Field("customer",
			rules.Assert("09", "customer is required", is.Present),
			rules.Field("name",
				rules.Assert("10", "customer name must use Latin-1 characters",
					is.FuncError("latin1", validateLatin1String),
				),
			),
			rules.Assert("50", "customer person needs a given name and a surname when the customer has no name",
				is.Func("person full name", partyPersonHasFullName),
			),
			rules.Assert("51", "customer person name must use Latin-1 characters",
				is.Func("person latin1", partyPersonNameIsLatin1),
			),
			rules.Assert("59", "customer name must be at most 80 characters",
				is.Func("name length", partyNameFits),
			),
			rules.Assert("60", "customer person given name and surname must be at most 60 characters each",
				is.Func("person name length", partyPersonNameFits),
			),
			rules.Field("tax_id",
				rules.Assert("11", "customer tax ID is required", is.Present),
			),
		),
		rules.When(is.Not(is.Func("simplified invoice", invoiceIsSimplified)),
			// A simplified invoice may identify the customer by tax code alone
			rules.Field("customer",
				rules.Field("addresses",
					rules.Assert("12", "customer addresses are required", is.Present),
				),
				rules.Assert("52", "customer person title must be 2 to 10 printable ASCII characters",
					is.Func("person title", partyPersonTitleFits),
				),
			),
			rules.Field("supplier",
				rules.Assert("62", "supplier person title must be 2 to 10 printable ASCII characters",
					is.Func("person title", partyPersonTitleFits),
				),
			),
			// Customer name required when tax_id code is present or people is nil
			rules.Assert("13", "customer name is required",
				is.Func("customer name check", invoiceCustomerHasNameOrPeople),
			),
			// Customer people required when name is empty
			rules.Assert("14", "customer people are required when name is empty",
				is.Func("customer people check", invoiceCustomerHasPeopleOrName),
			),
			// The simplified format carries no ordering documents or item references
			rules.Field("preceding",
				rules.Each(
					rules.Assert("45", "preceding document number and item reference must be 20 ASCII characters or fewer",
						is.Func("document reference fits", documentRefFits),
					),
				),
			),
			rules.Field("ordering",
				rules.Assert("46", "ordering document numbers and item references must be 20 ASCII characters or fewer",
					is.Func("ordering references fit", orderingRefsFit),
				),
			),
		),
		// Customer tax_id code required for Italian parties without fiscal code
		rules.When(is.Func("Italian customer without fiscal code", invoiceCustomerIsItalianWithoutFiscalCode),
			rules.Field("customer",
				rules.Field("tax_id",
					rules.Field("code",
						rules.Assert("15", "customer tax ID code is required for Italian parties without fiscal code",
							is.Present,
						),
					),
				),
			),
		),
		// Customer identity required for Italian parties without tax ID code
		rules.When(is.Func("Italian customer without tax ID code", invoiceCustomerIsItalianWithoutTaxIDCode),
			rules.Field("customer",
				rules.Field("identities",
					rules.Assert("16",
						fmt.Sprintf("customer requires identity with key '%s'", it.IdentityKeyFiscalCode),
						is.Func("has fiscal code", invoiceCustomerHasFiscalCodeIdentity),
					),
				),
			),
		),
		rules.Field("lines",
			rules.Each(
				rules.Assert("17", "line must have VAT tax category",
					bill.RequireLineTaxCategory(tax.CategoryVAT),
				),
				rules.Field("item",
					rules.Field("name",
						rules.Assert("18", "item name must use Latin-1 characters",
							is.FuncError("latin1", validateLatin1String),
						),
					),
					rules.Field("meta",
						rules.Assert("72", "item unit label must be 1 to 10 Basic Latin characters",
							is.Func("unit label fits UnitaMisura", itemUnitLabelFits),
						),
					),
				),
				rules.Field("cost",
					rules.Assert("71", "line cost reference must be 20 ASCII characters or fewer",
						is.MatchesRegexp(string20),
					),
				),
			),
		),
		rules.Field("discounts",
			rules.Each(
				rules.Assert("73", "discount reason must be at most 1000 Latin-1 characters when the discount has VAT",
					is.Func("reason fits Descrizione", discountReasonFits),
				),
			),
		),
		rules.Field("charges",
			rules.Each(
				rules.Assert("74", "charge reason must be at most 1000 Latin-1 characters when the charge has VAT",
					is.Func("reason fits Descrizione", chargeReasonFits),
				),
			),
		),
		// Ordering despatch validation
		rules.When(is.Func("has deferred tag", invoiceHasDeferredTag),
			rules.Field("ordering",
				rules.Field("despatch",
					rules.Each(
						rules.Field("issue_date",
							rules.Assert("19", "despatch issue date is required", is.Present),
						),
					),
				),
			),
		),
		rules.When(is.Func("no deferred tag", invoiceDoesNotHaveDeferredTag),
			rules.Field("ordering",
				rules.Field("despatch",
					rules.Assert("20", "despatch can only be set when invoice has deferred tag", is.Empty),
				),
			),
		),
		// Payment: instructions required when terms have due dates
		rules.Assert("21", "payment instructions are required when terms with due dates are present",
			is.Func("payment instructions check", invoicePaymentInstructionsPresent),
		),
		rules.Field("tax",
			rules.Field("ext",
				rules.Assert("23",
					fmt.Sprintf("'%s' FSM10 goes with document types TD07, TD08 and TD09 only", ExtKeyFormat),
					is.Func("simplified format matches document type", simplifiedFormatMatchesDocumentType),
				),
			),
		),
		simplifiedInvoiceRules(),
		// Issuer: a third party issuing the invoice must be identified and named
		rules.Assert("66", "issuer tax ID code or fiscal code is required",
			is.Func("issuer identification check", invoiceIssuerHasTaxIDCodeOrFiscalCode),
		),
		rules.Field("ordering",
			rules.Field("issuer",
				rules.Field("name",
					rules.Assert("67", "issuer name must use Latin-1 characters",
						is.FuncError("latin1", validateLatin1String),
					),
				),
				// The issuer's code is written as given, so it has to fit IdCodice
				rules.Field("tax_id",
					rules.Field("code",
						rules.Assert("64", "issuer tax ID code must be at most 28 characters",
							is.RuneLength(0, 28),
						),
					),
				),
				rules.Assert("53", "issuer person needs a given name and a surname when the issuer has no name",
					is.Func("person full name", partyPersonHasFullName),
				),
				rules.Assert("54", "issuer person name must use Latin-1 characters",
					is.Func("person latin1", partyPersonNameIsLatin1),
				),
				rules.Assert("55", "issuer person title must be 2 to 10 printable ASCII characters",
					is.Func("person title", partyPersonTitleFits),
				),
				rules.Assert("56", "issuer name must be at most 80 characters",
					is.Func("name length", partyNameFits),
				),
				rules.Assert("57", "issuer person given name and surname must be at most 60 characters each",
					is.Func("person name length", partyPersonNameFits),
				),
			),
		),
		rules.Assert("68", "issuer name or people is required",
			is.Func("issuer name check", invoiceIssuerHasNameOrPeople),
		),
		rules.Field("tax",
			rules.Field("ext",
				rules.Assert("69",
					fmt.Sprintf("tax extension '%s' must have a valid code", ExtKeyIssuerType),
					tax.ExtensionHasValidCode(ExtKeyIssuerType),
				),
			),
		),
		// FatturaPA keeps the third-party block for a third party acting for the
		// supplier; the simplified format has no such block.
		rules.When(is.Not(is.Func("simplified invoice", invoiceIsSimplified)),
			rules.Assert("70", "issuer is required when the issuer type is TZ",
				is.Func("third-party issuer named", invoiceThirdPartyIssuerIsNamed),
			),
		),
		rules.Assert("49", "ordering issuer must be removed: the customer issued this invoice (issuer type CC, always set for TD16-TD20, TD22, TD23, TD28)",
			is.Func("customer issuer names no third party", invoiceCustomerIssuerNamesNoThirdParty),
		),
		rules.Assert("63", "ordering issuer must not be the customer: remove it and set the issuer type to CC",
			is.Func("ordering issuer is not the customer", invoiceIssuerIsNotCustomer),
		),
		rules.Assert("65", "supplier and customer must be the same party for document types TD21 and TD27",
			is.Func("supplier is the customer", invoiceSupplierIsCustomer),
		),
	)
}

func billChargeRules() *rules.Set {
	return rules.For(new(bill.Charge),
		rules.When(is.Func("is fund contribution", chargeIsFundContribution),
			rules.Field("percent",
				rules.Assert("01", "fund contribution charge requires a percentage", is.Present),
			),
			rules.Field("ext",
				rules.Assert("02",
					fmt.Sprintf("fund contribution charge requires '%s' extension", ExtKeyFundType),
					tax.ExtensionsRequire(ExtKeyFundType),
				),
			),
			rules.Field("taxes",
				rules.Assert("03", "fund contribution charge must have VAT tax category",
					tax.SetHasCategory(tax.CategoryVAT),
				),
			),
			rules.Field("code",
				rules.Assert("04", "fund contribution charge code must be 20 ASCII characters or fewer",
					is.MatchesRegexp(string20),
				),
			),
		),
	)
}

// --- Helper functions for rules ---

func invoiceSupplierIsItalian(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil {
		return false
	}
	return isItalianParty(inv.Supplier)
}

func invoiceCustomerHasNameOrPeople(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Customer == nil {
		return true
	}
	c := inv.Customer
	// Name required when tax_id code is present or people is nil
	if (c.TaxID != nil && c.TaxID.Code != cbc.CodeEmpty) || c.People == nil {
		return c.Name != ""
	}
	return true
}

func invoiceCustomerHasPeopleOrName(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Customer == nil {
		return true
	}
	c := inv.Customer
	if c.Name == "" {
		return len(c.People) > 0
	}
	return true
}

func invoiceCustomerIsItalianWithoutFiscalCode(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Customer == nil {
		return false
	}
	return isItalianParty(inv.Customer) && !hasFiscalCode(inv.Customer)
}

func invoiceCustomerIsItalianWithoutTaxIDCode(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Customer == nil {
		return false
	}
	return isItalianParty(inv.Customer) && !partyHasTaxIDCode.Check(inv.Customer)
}

func invoiceCustomerHasFiscalCodeIdentity(val any) bool {
	ids, ok := val.([]*org.Identity)
	if !ok {
		return false
	}
	return org.IdentityForKey(ids, it.IdentityKeyFiscalCode) != nil
}

func invoiceIssuerHasTaxIDCodeOrFiscalCode(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Ordering == nil || inv.Ordering.Issuer == nil {
		return true
	}
	return partyHasTaxIDCode.Check(inv.Ordering.Issuer) || hasFiscalCode(inv.Ordering.Issuer)
}

// titlePattern matches the FatturaPA TitoloType after the schema collapses
// whitespace: 2 to 10 printable ASCII characters, none of them a leading or
// trailing space.
var titlePattern = regexp.MustCompile(`^[\x21-\x7E][\x20-\x7E]{0,8}[\x21-\x7E]$`)

// anagraficaPersonName returns the name the conversion writes as Nome and
// Cognome: the first person's, when the party is named after them or has no
// name of its own.
func anagraficaPersonName(val any) *org.Name {
	p, ok := val.(*org.Party)
	if !ok || p == nil || len(p.People) == 0 || p.People[0].Name == nil {
		return nil
	}
	n := p.People[0].Name
	if p.Name != "" && p.Name != n.Given+" "+n.Surname {
		return nil
	}
	return n
}

func partyPersonHasFullName(val any) bool {
	n := anagraficaPersonName(val)
	return n == nil || (n.Given != "" && n.Surname != "")
}

func partyPersonNameIsLatin1(val any) bool {
	n := anagraficaPersonName(val)
	return n == nil || (validateLatin1String(n.Given) == nil && validateLatin1String(n.Surname) == nil)
}

func partyPersonTitleFits(val any) bool {
	n := anagraficaPersonName(val)
	return n == nil || n.Prefix == "" || titlePattern.MatchString(n.Prefix)
}

func partyPersonNameFits(val any) bool {
	n := anagraficaPersonName(val)
	return n == nil || (utf8.RuneCountInString(n.Given) <= 60 && utf8.RuneCountInString(n.Surname) <= 60)
}

// partyNameFits checks the name written as Denominazione, which takes up to 80
// characters.
func partyNameFits(val any) bool {
	p, ok := val.(*org.Party)
	if !ok || p == nil || anagraficaPersonName(p) != nil {
		return true
	}
	return utf8.RuneCountInString(p.Name) <= 80
}

func invoiceIssuerHasNameOrPeople(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Ordering == nil || inv.Ordering.Issuer == nil {
		return true
	}
	return inv.Ordering.Issuer.Name != "" || len(inv.Ordering.Issuer.People) > 0
}

func invoiceThirdPartyIssuerIsNamed(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Tax.GetExt(ExtKeyIssuerType) != ExtCodeIssuerTypeThirdParty {
		return true
	}
	return inv.Ordering != nil && inv.Ordering.Issuer != nil
}

func invoiceCustomerIssuerNamesNoThirdParty(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Tax.GetExt(ExtKeyIssuerType) != ExtCodeIssuerTypeCustomer {
		return true
	}
	return inv.Ordering == nil || inv.Ordering.Issuer == nil
}

func invoiceIssuerIsNotCustomer(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Ordering == nil || inv.Ordering.Issuer == nil || inv.Customer == nil {
		return true
	}
	customerIDs := partyFiscalIDs(inv.Customer)
	for _, id := range partyFiscalIDs(inv.Ordering.Issuer) {
		if slices.Contains(customerIDs, id) {
			return false
		}
	}
	return true
}

// selfIssuedDocumentTypes are the document types a supplier issues to itself.
var selfIssuedDocumentTypes = []cbc.Code{"TD21", "TD27"}

// invoiceSupplierIsCustomer applies SDI check 00472, which requires the same
// party on both sides of a TD21 or TD27.
func invoiceSupplierIsCustomer(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Tax == nil || !inv.Tax.Ext.Get(ExtKeyDocumentType).In(selfIssuedDocumentTypes...) {
		return true
	}
	if inv.Supplier == nil || inv.Customer == nil {
		return true
	}
	supplierIDs := partyFiscalIDs(inv.Supplier)
	for _, id := range partyFiscalIDs(inv.Customer) {
		if slices.Contains(supplierIDs, id) {
			return true
		}
	}
	return false
}

func invoiceHasDeferredTag(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil {
		return false
	}
	return inv.HasTags(TagDeferred)
}

func invoiceDoesNotHaveDeferredTag(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil {
		return true
	}
	return !inv.HasTags(TagDeferred)
}

func invoicePaymentInstructionsPresent(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil || inv.Payment == nil {
		return true
	}
	p := inv.Payment
	if p.Terms != nil && len(p.Terms.DueDates) > 0 {
		return p.Instructions != nil
	}
	return true
}

func chargeIsFundContribution(val any) bool {
	c, ok := val.(*bill.Charge)
	if !ok || c == nil {
		return false
	}
	return c.Key.Has(KeyFundContribution)
}

func hasFiscalCode(party *org.Party) bool {
	if party == nil {
		return false
	}
	return org.IdentityForKey(party.Identities, it.IdentityKeyFiscalCode) != nil

}

func isItalianParty(party *org.Party) bool {
	if party == nil || party.TaxID == nil {
		return false
	}
	return party.TaxID.Country.In("IT")
}

func invoiceNumberFits(val any) bool {
	inv, ok := val.(*bill.Invoice)
	if !ok || inv == nil {
		return true
	}
	return string20.MatchString(inv.Series.Join(inv.Code).String())
}

func documentNumberFits(val any) bool {
	ref, ok := val.(*org.DocumentRef)
	if !ok || ref == nil {
		return true
	}
	return string20.MatchString(ref.Series.Join(ref.Code).String())
}

func documentRefFits(val any) bool {
	ref, ok := val.(*org.DocumentRef)
	if !ok || ref == nil {
		return true
	}
	if !documentNumberFits(ref) {
		return false
	}
	// The converter writes only the last item identity as NumItem.
	var item *org.Identity
	for _, id := range ref.Identities {
		if id != nil && id.Key == org.IdentityKeyItem {
			item = id
		}
	}
	return item == nil || string20.MatchString(item.Code.String())
}

func orderingRefsFit(val any) bool {
	o, ok := val.(*bill.Ordering)
	if !ok || o == nil {
		return true
	}
	for _, refs := range [][]*org.DocumentRef{o.Purchases, o.Contracts, o.Tender, o.Receiving} {
		for _, ref := range refs {
			if !documentRefFits(ref) {
				return false
			}
		}
	}
	// A despatch reference (DatiDDT) carries only its number, not an item reference.
	for _, ref := range o.Despatch {
		if !documentNumberFits(ref) {
			return false
		}
	}
	return true
}

// itemUnitLabelFits checks that a unit label kept in the item meta fits
// UnitaMisura, where the FatturaPA conversion writes it.
// discountReasonFits checks the reason of a discount with VAT, which becomes
// the Descrizione of a line.
func discountReasonFits(val any) bool {
	d, ok := val.(*bill.Discount)
	if !ok || d == nil || d.Taxes.Get(tax.CategoryVAT) == nil {
		return true
	}
	return fitsDescrizione(d.Reason)
}

// chargeReasonFits checks the reason of a charge with VAT, which becomes the
// Descrizione of a line. Stamp duty and fund contributions have their own
// elements.
func chargeReasonFits(val any) bool {
	c, ok := val.(*bill.Charge)
	if !ok || c == nil || c.Taxes.Get(tax.CategoryVAT) == nil {
		return true
	}
	if c.Key.Has(bill.ChargeKeyStampDuty) || c.Key.Has(KeyFundContribution) {
		return true
	}
	return fitsDescrizione(c.Reason)
}

// stampDutyReasonFits checks the reason of a stamp duty charge.
func stampDutyReasonFits(val any) bool {
	c, ok := val.(*bill.Charge)
	if !ok || c == nil || !c.Key.Has(bill.ChargeKeyStampDuty) {
		return true
	}
	return fitsDescrizione(c.Reason)
}

// fitsDescrizione matches FatturaPA's String1000LatinType.
func fitsDescrizione(text string) bool {
	return utf8.RuneCountInString(text) <= 1000 && validateLatin1String(text) == nil
}

func itemUnitLabelFits(val any) bool {
	meta, _ := val.(cbc.Meta)
	label := meta[MetaKeyUnitLabel]
	return label == "" || string10.MatchString(label)
}
