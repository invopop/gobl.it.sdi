package fatturapa

import (
	"encoding/xml"
	"errors"
	"fmt"

	sdi "github.com/invopop/gobl.it.sdi/addon"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/org"
	"github.com/invopop/gobl/tax"
	"github.com/invopop/xmlctx"
)

// ParsedHeader holds the transmission data and customer read from the header
// of a FatturaPA document.
type ParsedHeader struct {
	// TransmissionData is the DatiTrasmissione block as written, or nil when the
	// document has none; it keeps the recipient code and PEC that Parse turns
	// into customer inboxes.
	TransmissionData *TransmissionData
	// Customer is the CessionarioCommittente block as a party, converted as
	// Parse does but not normalized, or nil when the document has none.
	Customer *org.Party
}

// ParseHeader reads only the header of an ordinary or simplified FatturaPA
// document, so body content that Parse can't decode or convert doesn't stop it
// as long as the XML is well formed.
func ParseHeader(doc []byte) (*ParsedHeader, error) {
	convertedDoc, err := convertToUTF8(doc)
	if err != nil {
		return nil, fmt.Errorf("convert encoding: %w", err)
	}

	ns, err := rootNamespace(convertedDoc)
	if err != nil {
		return nil, fmt.Errorf("unmarshal document: %w", err)
	}
	if ns == namespaceFatturaPASimplified {
		return parseSimplifiedHeader(convertedDoc)
	}

	d := new(struct {
		XMLName xml.Name `xml:"p:FatturaElettronica"`
		Header  *Header  `xml:"FatturaElettronicaHeader"`
	})
	if err := xmlctx.Unmarshal(convertedDoc, d, xmlctx.WithNamespaces(map[string]string{
		"p":   namespaceFatturaPA,
		"ds":  namespaceDSig,
		"xsi": namespaceXSI,
	})); err != nil {
		return nil, fmt.Errorf("unmarshal document: %w", err)
	}
	if d.Header == nil {
		return nil, errors.New("unmarshal document: missing header")
	}

	return &ParsedHeader{
		TransmissionData: d.Header.TransmissionData,
		Customer:         goblOrgPartyFromCustomer(d.Header.Customer),
	}, nil
}

func goblBillInvoiceAddHeader(inv *bill.Invoice, header *Header) {
	if inv == nil || header == nil {
		return
	}

	inv.Supplier = goblOrgPartyFromSupplier(header.Supplier)
	inv.Customer = goblOrgPartyFromCustomer(header.Customer)

	goblBillInvoiceAddIssuer(inv, header)

	// Need to do after customer is set
	goblBillInvoiceAddTransmission(inv, header.TransmissionData)
}

func goblBillInvoiceAddIssuer(inv *bill.Invoice, header *Header) {
	if inv == nil || header == nil {
		return
	}

	if header.IssuerType != "" {
		inv.Tax = inv.Tax.MergeExtensions(tax.ExtensionsOf(cbc.CodeMap{
			sdi.ExtKeyIssuerType: cbc.Code(header.IssuerType),
		}))
	}

	issuer := goblOrgPartyFromThirdPartyIssuer(header.ThirdPartyIssuer)
	if issuer == nil {
		return
	}

	if inv.Ordering == nil {
		inv.Ordering = new(bill.Ordering)
	}
	inv.Ordering.Issuer = issuer
}
