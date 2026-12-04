package sdi_test

import (
	"fmt"
	"strings"
	"testing"

	sdi "github.com/invopop/gobl.it.sdi/addon"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/cal"
	"github.com/invopop/gobl/cbc"
	"github.com/invopop/gobl/currency"
	"github.com/invopop/gobl/norm"
	"github.com/invopop/gobl/num"
	"github.com/invopop/gobl/org"
	"github.com/invopop/gobl/pay"
	"github.com/invopop/gobl/regimes/it"
	"github.com/invopop/gobl/rules"
	"github.com/invopop/gobl/tax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testInvoiceStandard(t *testing.T) *bill.Invoice {
	t.Helper()
	i := &bill.Invoice{
		Regime:   tax.WithRegime("IT"),
		Addons:   tax.WithAddons(sdi.V1),
		Code:     "123TEST",
		Currency: "EUR",
		Tax: &bill.Tax{
			PricesInclude: tax.CategoryVAT,
			Ext: tax.ExtensionsOf(cbc.CodeMap{
				sdi.ExtKeyDocumentType: "TD01",
				sdi.ExtKeyFormat:       "FPA12",
			}),
		},
		Type: bill.InvoiceTypeStandard,
		Supplier: &org.Party{
			Name: "Test Supplier",
			TaxID: &tax.Identity{
				Country: "IT",
				Code:    "12345678903",
			},
			Addresses: []*org.Address{
				{
					Street:   "Via di Test",
					Code:     "12345",
					Locality: "Rome",
					Country:  "IT",
					Number:   "3",
				},
			},
		},
		Customer: &org.Party{
			Name: "Test Customer",
			TaxID: &tax.Identity{
				Country: "IT",
				Code:    "13029381004",
			},
			Addresses: []*org.Address{
				{
					Street:   "Piazza di Test",
					Code:     "38342",
					Locality: "Venezia",
					Country:  "IT",
					Number:   "1",
				},
			},
		},
		IssueDate: cal.MakeDate(2022, 6, 13),
		Lines: []*bill.Line{
			{
				Quantity: num.MakeAmount(10, 0),
				Item: &org.Item{
					Name:  "Test Item",
					Price: num.NewAmount(10000, 2),
				},
				Taxes: tax.Set{
					{
						Category: "VAT",
						Rate:     "general",
					},
				},
				Discounts: []*bill.LineDiscount{
					{
						Reason:  "Testing",
						Percent: num.NewPercentage(10, 2),
					},
				},
			},
		},
	}
	return i
}

func withSDIContext() rules.WithContext {
	return func(rc *rules.Context) {
		rc.Set(rules.ContextKey(sdi.V1), tax.AddonForKey(sdi.V1))
	}
}

func TestInvoiceValidation(t *testing.T) {
	t.Run("basic", func(t *testing.T) {

		inv := testInvoiceStandard(t)
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})
	t.Run("missing tax extensions", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		require.NoError(t, inv.Calculate())
		inv.Tax.Ext = tax.Extensions{}
		err := rules.Validate(inv)
		require.ErrorContains(t, err, "tax requires 'it-sdi-document-type' and 'it-sdi-format' extensions")
	})

	t.Run("non-EUR currency without exchange rates", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Currency = "USD"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "[GOBL-IT-SDI-BILL-INVOICE-22] invoice must be in EUR or provide exchange rate for conversion")
	})

	t.Run("non-EUR currency with exchange rates", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Currency = "USD"
		inv.ExchangeRates = []*currency.ExchangeRate{
			{
				From:   "USD",
				To:     "EUR",
				Amount: num.MakeAmount(875967, 6),
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.NoError(t, err)
	})
}

func TestInvoiceNormalization(t *testing.T) {

	t.Run("supplier fiscal regime", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		assert.Equal(t, "RF01", inv.Supplier.Ext.Get(sdi.ExtKeyFiscalRegime).String())
	})

	t.Run("strip +39 from italian supplier telephone", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "+39333123456"}}
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		require.Len(t, inv.Supplier.Telephones, 1)
		assert.Equal(t, "333123456", inv.Supplier.Telephones[0].Number)
	})

	t.Run("non-italian supplier telephone not normalized", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.TaxID.Country = "FR"
		inv.Supplier.Telephones = []*org.Telephone{{Number: "+39333123456"}}
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		require.Len(t, inv.Supplier.Telephones, 1)
		assert.Equal(t, "+39333123456", inv.Supplier.Telephones[0].Number)
	})

	t.Run("no telephones nothing happens", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = nil
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		assert.Nil(t, inv.Supplier.Telephones)
	})

	t.Run("italian supplier telephone without +39 prefix not normalized", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "333123456"}}
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		require.Len(t, inv.Supplier.Telephones, 1)
		assert.Equal(t, "333123456", inv.Supplier.Telephones[0].Number)
	})

	t.Run("with issuer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "Test Issuer",
				TaxID: &tax.Identity{
					Country: "IT",
					Code:    "12345678903",
				},
			},
		}
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		assert.Equal(t, sdi.ExtCodeIssuerTypeThirdParty, inv.Tax.Ext.Get(sdi.ExtKeyIssuerType))
	})

	t.Run("explicit issuer type is kept", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, sdi.ExtCodeIssuerTypeCustomer)
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		assert.Equal(t, sdi.ExtCodeIssuerTypeCustomer, inv.Tax.Ext.Get(sdi.ExtKeyIssuerType))
	})

	t.Run("issued by supplier", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		norm.Normalize(inv, tax.AddonContext(sdi.V1))
		assert.Empty(t, inv.Tax.Ext.Get(sdi.ExtKeyIssuerType).String())
	})
}

func TestSupplierValidation(t *testing.T) {
	t.Run("supplier named after its person with a short title", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Name = "Mario Rossi"
		inv.Supplier.People = []*org.Person{{Name: &org.Name{Prefix: "Dott.", Given: "Mario", Surname: "Rossi"}}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("supplier named after its person with a long title", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Name = "Mario Rossi"
		inv.Supplier.People = []*org.Person{{Name: &org.Name{Prefix: "Dottore Commercialista", Given: "Mario", Surname: "Rossi"}}}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "supplier person title must be 2 to 10 printable ASCII characters")
	})

	t.Run("supplier named after its person with a long given name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		given := strings.Repeat("M", 61)
		inv.Supplier.Name = given + " Rossi"
		inv.Supplier.People = []*org.Person{{Name: &org.Name{Given: given, Surname: "Rossi"}}}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "supplier person given name and surname must be at most 60 characters each")
	})

	t.Run("supplier name longer than 80 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Name = strings.Repeat("S", 81)
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "supplier name must be at most 80 characters")
	})

	t.Run("with supplier registration details", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Registration = &org.Registration{
			Entry:  "123456",
			Office: "Rome",
		}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("with supplier missing registration details", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Registration = &org.Registration{
			Entry: "123456",
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "supplier registration office is required")
	})

	t.Run("with invalid tax ID code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.TaxID = &tax.Identity{
			Country: "IT",
			Code:    "RSSGNN60R30H501U",
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid Italian VAT identity code")
	})

	t.Run("missing supplier", func(t *testing.T) {
		// Verify normalizer doesn't panic with nil supplier
		inv := testInvoiceStandard(t)
		inv.Supplier = nil
		assert.NotPanics(t, func() {
			norm.Normalize(inv, tax.AddonContext(sdi.V1))
		})
	})

	t.Run("valid Latin-1 supplier name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Test with valid Latin-1 characters including accented characters
		inv.Supplier.Name = "Società di Test SRL àáâãäåæçèéêë"
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("invalid supplier name with non-Latin-1 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Test with emoji (outside Latin-1 range)
		inv.Supplier.Name = "Test Supplier 😊"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "supplier name must use Latin-1 characters")
	})

	t.Run("invalid supplier name with Greek characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Test with Greek characters (outside Latin-1 range)
		inv.Supplier.Name = "Test Supplier αβγδε"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "supplier name must use Latin-1 characters")
	})
}

func TestCustomerValidation(t *testing.T) {
	id := &org.Identity{
		Key:  it.IdentityKeyFiscalCode,
		Code: "RSSGNN60R30H501U",
	}
	t.Run("valid", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.TaxID = &tax.Identity{
			Country: "IT",
			Code:    "",
		}
		inv.Customer.Identities = append(inv.Customer.Identities, id)
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("missing tax_id", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.TaxID = nil
		inv.Customer.Identities = append(inv.Customer.Identities, id)
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "customer tax ID is required")
	})

	t.Run("missing tax id code and identity", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.TaxID = &tax.Identity{
			Country: "IT",
			Code:    "",
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		// ensure contains both errors
		assert.ErrorContains(t, err, fmt.Sprintf("customer requires identity with key '%s'", it.IdentityKeyFiscalCode))
		assert.ErrorContains(t, err, "customer tax ID code is required")
	})

	t.Run("missing address", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.Addresses = nil
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer addresses are required")
	})

	t.Run("missing customer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer = nil
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer is required")
	})

	t.Run("valid Latin-1 customer name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Test with valid Latin-1 characters including special symbols
		inv.Customer.Name = "Cliente & Cia. S.p.A. ñöüß"
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("invalid customer name with Chinese characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Test with Chinese characters (outside Latin-1 range)
		inv.Customer.Name = "测试客户"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer name must use Latin-1 characters")
	})

	t.Run("missing customer name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.Name = ""
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer name is required")
	})

	t.Run("missing customer people with identity", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.TaxID.Code = ""
		inv.Customer.Name = ""
		inv.Customer.Identities = append(inv.Customer.Identities, id)
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer name is required")
		assert.ErrorContains(t, err, "customer people are required when name is empty")
	})

	privateCustomer := func(t *testing.T, name *org.Name) *bill.Invoice {
		inv := testInvoiceStandard(t)
		inv.Customer.TaxID.Code = ""
		inv.Customer.Name = ""
		inv.Customer.Identities = append(inv.Customer.Identities, id)
		inv.Customer.People = []*org.Person{{Name: name}}
		return inv
	}

	t.Run("customer person with full name and title", func(t *testing.T) {
		inv := privateCustomer(t, &org.Name{Prefix: "Dott.", Given: "Mario", Surname: "Rossi"})
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("customer name takes the place of its people", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.People = []*org.Person{{Name: &org.Name{Surname: "Rossi", Prefix: "Dottore Commercialista"}}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("customer person with only a given name", func(t *testing.T) {
		inv := privateCustomer(t, &org.Name{Given: "Mario"})
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer person needs a given name and a surname when the customer has no name")
	})

	t.Run("customer person name with non-latin characters", func(t *testing.T) {
		inv := privateCustomer(t, &org.Name{Given: "Mario", Surname: "日本"})
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer person name must use Latin-1 characters")
	})

	t.Run("customer person title longer than 10 characters", func(t *testing.T) {
		inv := privateCustomer(t, &org.Name{Prefix: "Dottore Commercialista", Given: "Mario", Surname: "Rossi"})
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer person title must be 2 to 10 printable ASCII characters")
	})

	t.Run("customer name longer than 80 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.Name = strings.Repeat("C", 81)
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer name must be at most 80 characters")
	})

	t.Run("customer person given name longer than 60 characters", func(t *testing.T) {
		inv := privateCustomer(t, &org.Name{Given: strings.Repeat("M", 61), Surname: "Rossi"})
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer person given name and surname must be at most 60 characters each")
	})

	t.Run("customer person title outside ASCII", func(t *testing.T) {
		inv := privateCustomer(t, &org.Name{Prefix: "Mª", Given: "Maria", Surname: "Rossi"})
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "customer person title must be 2 to 10 printable ASCII characters")
	})
}

func TestSupplierTelephoneValidation(t *testing.T) {
	t.Run("valid italian supplier telephone", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "A1B2C3"}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("invalid italian supplier telephone too short", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "1234"}}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "Italian telephone number length must be between 5 and 12")
	})

	t.Run("valid italian supplier telephone with symbols", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "+39333123456"}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("valid italian number, because normalized", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "+393331234567"}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
		assert.Equal(t, "3331234567", inv.Supplier.Telephones[0].Number)
	})

	t.Run("invalid italian supplier telephone too long", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "1233312345678"}}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "Italian telephone number length must be between 5 and 12")
	})

	t.Run("missing italian supplier telephones", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// No telephones set
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("non-italian supplier telephone not validated", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.TaxID.Country = "FR"
		inv.Supplier.Telephones = []*org.Telephone{{Number: "1234"}} // Too short, but should be ignored
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("italian supplier telephone too short without prefix", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = []*org.Telephone{{Number: "1234"}}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "Italian telephone number length must be between 5 and 12")
	})

	t.Run("no telephones nothing validated", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Telephones = nil
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})
}

func TestTaxValidation(t *testing.T) {
	t.Run("missing tax", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		require.NoError(t, inv.Calculate())
		inv.Tax = nil
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "tax is required")
	})
}

func TestChargesValidation(t *testing.T) {
	t.Run("charge with no key", func(t *testing.T) {
		c := &bill.Charge{
			Percent: num.NewPercentage(10, 2),
		}
		err := rules.Validate(c, withSDIContext())
		assert.NoError(t, err)
	})

	t.Run("fund contribution charge missing extension", func(t *testing.T) {
		c := &bill.Charge{
			Key:     sdi.KeyFundContribution,
			Percent: num.NewPercentage(10, 2),
			Taxes: tax.Set{
				{
					Category: tax.CategoryVAT,
					Rate:     "standard",
				},
			},
		}
		err := rules.Validate(c, withSDIContext())
		assert.ErrorContains(t, err, fmt.Sprintf("fund contribution charge requires '%s' extension", sdi.ExtKeyFundType))
	})

	t.Run("fund contribution charge with valid extension", func(t *testing.T) {
		c := &bill.Charge{
			Key:     sdi.KeyFundContribution,
			Percent: num.NewPercentage(10, 2),
			Taxes: tax.Set{
				{
					Category: tax.CategoryVAT,
					Rate:     "standard",
					Percent:  num.NewPercentage(22, 2),
				},
			},
			Ext: tax.ExtensionsOf(cbc.CodeMap{
				sdi.ExtKeyFundType: "TC04",
			}),
		}
		err := rules.Validate(c, withSDIContext())
		assert.NoError(t, err)
	})

	t.Run("nil charge", func(t *testing.T) {
		var c *bill.Charge
		err := rules.Validate(c, withSDIContext())
		assert.NoError(t, err)
	})

	t.Run("fund contribution charge with missing taxes", func(t *testing.T) {
		c := &bill.Charge{
			Key:     sdi.KeyFundContribution,
			Percent: num.NewPercentage(10, 2),
			Ext: tax.ExtensionsOf(cbc.CodeMap{
				sdi.ExtKeyFundType: "TC04",
			}),
		}
		err := rules.Validate(c, withSDIContext())
		assert.ErrorContains(t, err, "fund contribution charge must have VAT tax category")
	})

	t.Run("fund contribution charge with missing percentage", func(t *testing.T) {
		c := &bill.Charge{
			Key:    sdi.KeyFundContribution,
			Amount: num.MakeAmount(100, 2),
			Taxes: tax.Set{
				{
					Category: tax.CategoryVAT,
					Rate:     "standard",
				},
			},
			Ext: tax.ExtensionsOf(cbc.CodeMap{
				sdi.ExtKeyFundType: "TC04",
			}),
		}
		err := rules.Validate(c, withSDIContext())
		assert.ErrorContains(t, err, "fund contribution charge requires a percentage")
	})

	t.Run("fund contribution charge code length", func(t *testing.T) {
		charge := func(code cbc.Code) *bill.Charge {
			return &bill.Charge{
				Key:     sdi.KeyFundContribution,
				Code:    code,
				Percent: num.NewPercentage(4, 2),
				Taxes:   tax.Set{{Category: tax.CategoryVAT, Rate: "general", Percent: num.NewPercentage(22, 2)}},
				Ext:     tax.ExtensionsOf(cbc.CodeMap{sdi.ExtKeyFundType: "TC04"}),
			}
		}
		assert.NoError(t, rules.Validate(charge(codeOf20), withSDIContext()))
		assert.ErrorContains(t, rules.Validate(charge(codeOf21), withSDIContext()),
			"fund contribution charge code must be 20 ASCII characters or fewer")
	})
}

func TestPaymentValidation(t *testing.T) {

	t.Run("payment advances", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Payment = &bill.PaymentDetails{
			Advances: []*pay.Record{
				{
					Description: "Paid up front",
					Percent:     num.NewPercentage(100, 3),
					Key:         "card",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("payment terms missing instructions", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Payment = &bill.PaymentDetails{
			Terms: &pay.Terms{
				DueDates: []*pay.DueDate{
					{
						Date:    cal.NewDate(2022, 6, 13),
						Percent: num.NewPercentage(100, 3),
					},
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "payment instructions are required when terms with due dates are present")
	})

	t.Run("payment terms with no due dates", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Payment = &bill.PaymentDetails{
			Terms: &pay.Terms{
				Key: "instant",
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.NoError(t, err)
	})

	t.Run("payment terms with instructions", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Payment = &bill.PaymentDetails{
			Terms: &pay.Terms{
				DueDates: []*pay.DueDate{
					{
						Date:    cal.NewDate(2022, 6, 13),
						Percent: num.NewPercentage(100, 3),
					},
				},
			},
			Instructions: &pay.Instructions{
				Key: "card",
			},
		}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
		assert.Equal(t, "MP08", inv.Payment.Instructions.Ext.Get(sdi.ExtKeyPaymentMeans).String())
	})

}

func TestAddressesValidation(t *testing.T) {
	t.Run("missing addresses", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Addresses = nil
		inv.Customer.Addresses = nil
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "supplier addresses are required")
		assert.Contains(t, err.Error(), "customer addresses are required")
	})

	t.Run("missing country", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Addresses[0].Country = ""
		inv.Customer.Addresses[0].Country = ""
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "country is required")
	})

	t.Run("invalid code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.Addresses[0].Code = "123456"
		inv.Supplier.Addresses[0].Code = "123456"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "Italian address code must be 5 digits")
	})

	t.Run("codes in foreign country", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.Addresses[0].Country = "AT"
		inv.Supplier.Addresses[0].Country = "AT"
		inv.Customer.Addresses[0].Code = "1234"
		inv.Supplier.Addresses[0].Code = "1234"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.NoError(t, err)
	})

	t.Run("valid Latin-1 address fields", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Test with valid Latin-1 characters in address
		inv.Supplier.Addresses[0].Street = "Via dell'Università ñ°"
		inv.Supplier.Addresses[0].Locality = "Città di Castello àèìòù"
		inv.Customer.Addresses[0].Street = "Rue de la Paix é"
		inv.Customer.Addresses[0].Locality = "Saint-Étienne ç"
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("invalid supplier address street with emoji", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Addresses[0].Street = "Via Test 🏠"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "street must use Latin-1 characters")
	})

	t.Run("invalid supplier postbox  with emoji", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Addresses[0].Street = ""
		inv.Supplier.Addresses[0].PostOfficeBox = "post 🏠"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "post office box must use Latin-1 characters")
	})

	t.Run("missing supplier address street and postbox", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Addresses[0].Street = ""
		inv.Supplier.Addresses[0].PostOfficeBox = ""
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "either street or post office box must be set")
	})

	t.Run("invalid customer address street with Japanese characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Customer.Addresses[0].Street = "テスト通り"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "street must use Latin-1 characters")
	})

	t.Run("multiple address validation errors", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		// Set multiple invalid fields to test comprehensive validation
		inv.Supplier.Name = "Test 中文"
		inv.Customer.Name = "Cliente 🎉"
		inv.Supplier.Addresses[0].Street = "Via Test 🏠"
		inv.Customer.Addresses[0].Locality = "Città 한국어"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)

		// Should contain multiple validation errors for Latin-1 violations
		assert.ErrorContains(t, err, "must use Latin-1 characters")

		// Check that relevant fields are mentioned in the error
		errStr := err.Error()
		assert.Contains(t, errStr, "supplier")
		assert.Contains(t, errStr, "customer")
	})
}

func TestRetainedTaxesValidation(t *testing.T) {
	inv := testInvoiceStandard(t)
	inv.Lines[0].Taxes = append(inv.Lines[0].Taxes, &tax.Combo{
		Category: "IRPEF",
		Percent:  num.NewPercentage(20, 2),
	})
	require.NoError(t, inv.Calculate())
	err := rules.Validate(inv)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), fmt.Sprintf("retained tax combo requires '%s' extension", sdi.ExtKeyRetained))
	}

	inv = testInvoiceStandard(t)
	inv.Lines[0].Taxes = append(inv.Lines[0].Taxes, &tax.Combo{
		Category: "IRPEF",
		Ext: tax.ExtensionsOf(cbc.CodeMap{
			sdi.ExtKeyRetained: "A",
		}),
		Percent: num.NewPercentage(20, 2),
	})
	require.NoError(t, inv.Calculate())
	require.NoError(t, rules.Validate(inv))

	// 23% withheld on half the line: the effective 11.50% is the percent and
	// the statutory rate goes in the extension.
	withStatutoryRate := func(t *testing.T, rate cbc.Code, percent *num.Percentage) *bill.Invoice {
		inv := testInvoiceStandard(t)
		inv.Lines[0].Taxes = append(inv.Lines[0].Taxes, &tax.Combo{
			Category: "IRES",
			Ext: tax.ExtensionsOf(cbc.CodeMap{
				sdi.ExtKeyRetained:     "A",
				sdi.ExtKeyRetainedRate: rate,
			}),
			Percent: percent,
		})
		require.NoError(t, inv.Calculate())
		return inv
	}

	t.Run("statutory rate on a reduced base", func(t *testing.T) {
		inv := withStatutoryRate(t, "23.00", num.NewPercentage(1150, 4))
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("statutory rate without two decimals", func(t *testing.T) {
		inv := withStatutoryRate(t, "23", num.NewPercentage(1150, 4))
		err := rules.Validate(inv)
		require.ErrorContains(t, err, "GOBL-IT-SDI-TAX-COMBO-03")
		assert.ErrorContains(t, err, fmt.Sprintf("retained tax combo '%s' extension must be a percentage between 0.00 and 100.00 with two decimals", sdi.ExtKeyRetainedRate))
	})

	t.Run("statutory rate not above the percent", func(t *testing.T) {
		inv := withStatutoryRate(t, "23.00", num.NewPercentage(23, 2))
		err := rules.Validate(inv)
		require.ErrorContains(t, err, "GOBL-IT-SDI-TAX-COMBO-04")
		assert.ErrorContains(t, err, fmt.Sprintf("retained tax combo '%s' extension must be greater than the percent", sdi.ExtKeyRetainedRate))
	})

	t.Run("statutory rate without a percent", func(t *testing.T) {
		inv := withStatutoryRate(t, "23.00", nil)
		require.ErrorContains(t, rules.Validate(inv), "GOBL-IT-SDI-TAX-COMBO-04")
	})

	t.Run("statutory rate on a VAT combo", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Lines[0].Taxes[0].Ext = inv.Lines[0].Taxes[0].Ext.Set(sdi.ExtKeyRetainedRate, "23.00")
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		require.ErrorContains(t, err, "GOBL-IT-SDI-TAX-COMBO-05")
		assert.ErrorContains(t, err, fmt.Sprintf("'%s' extension is only for retained taxes", sdi.ExtKeyRetainedRate))
	})
}

func TestInvoiceLineValidation(t *testing.T) {
	t.Run("missing item tax addon", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Lines = append(inv.Lines, &bill.Line{
			Quantity: num.MakeAmount(10, 0),
			Item: &org.Item{
				Name:  "Test Item",
				Price: num.NewAmount(10000, 2),
			},
			// No taxes!
		})
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		require.ErrorContains(t, err, "line must have VAT tax category")
	})

	t.Run("invalid item tax category", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Lines = append(inv.Lines, &bill.Line{
			Quantity: num.MakeAmount(10, 0),
			Item: &org.Item{
				Name:  "Test Item",
				Price: num.NewAmount(10000, 2),
			},
			Taxes: tax.Set{
				{
					Category: "GST",
					Key:      "standard",
				},
			},
		})
		// Cannot use inv.Calculate() here because GST is not a valid category in IT regime
		err := rules.Validate(inv, withSDIContext())
		require.ErrorContains(t, err, "line must have VAT tax category")
	})

	t.Run("missing line", func(t *testing.T) {
		// Nil lines should not cause a panic in SDI rules
		inv := testInvoiceStandard(t)
		inv.Lines = []*bill.Line{nil}
		// Cannot use Calculate() with nil lines; validate directly
		err := rules.Validate(inv, withSDIContext())
		// SDI addon shouldn't add errors for nil lines
		if err != nil {
			assert.NotContains(t, err.Error(), "GOBL-IT-SDI-BILL-INVOICE-17")
		}
	})

	t.Run("missing line item", func(t *testing.T) {
		// Nil item should not cause a panic in SDI rules
		inv := testInvoiceStandard(t)
		inv.Lines[0].Item = nil
		// Cannot use Calculate() with nil item; validate directly
		err := rules.Validate(inv, withSDIContext())
		// SDI addon shouldn't add item name errors for nil items
		if err != nil {
			assert.NotContains(t, err.Error(), "GOBL-IT-SDI-BILL-INVOICE-18")
		}
	})

	t.Run("with invalid item name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Lines[0].Item.Name = "Test Item €"
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		require.ErrorContains(t, err, "item name must use Latin-1 characters")
	})

	t.Run("cost reference length", func(t *testing.T) {
		const tooLong = "line cost reference must be 20 ASCII characters or fewer"

		inv := testInvoiceStandard(t)
		inv.Lines[0].Cost = codeOf20
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))

		inv.Lines[0].Cost = codeOf21
		require.NoError(t, inv.Calculate())
		require.ErrorContains(t, rules.Validate(inv), tooLong)

		// RiferimentoAmministrazione takes Basic Latin characters only
		inv.Lines[0].Cost = "CAPITOLO-È"
		require.NoError(t, inv.Calculate())
		require.ErrorContains(t, rules.Validate(inv), tooLong)
	})
}

func TestOrderingValidation(t *testing.T) {
	t.Run("despatch without deferred tag", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					Code:      "12345",
					IssueDate: cal.NewDate(2022, 1, 1),
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "despatch can only be set when invoice has deferred tag")
	})

	t.Run("despatch with deferred tag and valid data", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					Code:      "12345",
					IssueDate: cal.NewDate(2022, 1, 1),
				},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer with tax ID", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "Test Issuer",
				TaxID: &tax.Identity{
					Country: "IT",
					Code:    "12345678903",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer with fiscal code only", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "Test Issuer",
				Identities: []*org.Identity{
					{
						Key:  it.IdentityKeyFiscalCode,
						Code: "RSSMRA80A01H501U",
					},
				},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer with non-latin name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "日本会社",
				TaxID: &tax.Identity{
					Country: "IT",
					Code:    "12345678903",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer name must use Latin-1 characters")
	})

	t.Run("issuer with accented latin name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "Società Générale S.à r.l.",
				TaxID: &tax.Identity{
					Country: "IT",
					Code:    "12345678903",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer person name with latin characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Given: "Mario", Surname: "Rossi"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer person given name with non-latin characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Given: "日本", Surname: "Rossi"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person name must use Latin-1 characters")
	})

	t.Run("issuer person title outside ASCII", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Given: "Mario", Surname: "Rossi", Prefix: "会社"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person title must be 2 to 10 printable ASCII characters")
	})

	t.Run("issuer person surname with non-latin characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Given: "Mario", Surname: "会社"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person name must use Latin-1 characters")
	})

	t.Run("issuer person with a short title", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Prefix: "Dott.", Given: "Mario", Surname: "Rossi"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	// The schema collapses whitespace, so a trailing space would leave one character.
	t.Run("issuer person title with a trailing space", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Prefix: "A ", Given: "Mario", Surname: "Rossi"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person title must be 2 to 10 printable ASCII characters")
	})

	t.Run("issuer person with only a surname", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Surname: "Rossi"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person needs a given name and a surname when the issuer has no name")
	})

	t.Run("issuer person title longer than 10 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Prefix: "Dottore Commercialista", Given: "Mario", Surname: "Rossi"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person title must be 2 to 10 printable ASCII characters")
	})

	// The converter emits the party name when set, so unused person names
	// cannot make a valid invoice fail.
	t.Run("issuer name preferred over a non-latin person name", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "Fatturazione Terzi S.r.l.",
				People: []*org.Person{
					{Name: &org.Name{Given: "日本", Surname: "会社"}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "12345678903"},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer without name or people", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				TaxID: &tax.Identity{
					Country: "IT",
					Code:    "12345678903",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer name or people is required")
	})

	t.Run("invalid issuer type code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, cbc.Code("XX"))
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "must have a valid code")
	})

	t.Run("issuer without tax ID code or fiscal code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name: "Test Issuer",
				TaxID: &tax.Identity{
					Country: "IT",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer tax ID code or fiscal code is required")
	})

	t.Run("CC without an issuer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, sdi.ExtCodeIssuerTypeCustomer)
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("TZ without an issuer on a simplified invoice", func(t *testing.T) {
		inv := testInvoiceSimplified(t)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, sdi.ExtCodeIssuerTypeThirdParty)
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("issuer tax ID code longer than 28 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name:  "Test Issuer",
				TaxID: &tax.Identity{Country: "JP", Code: cbc.Code(strings.Repeat("1", 29))},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer tax ID code must be at most 28 characters")
	})

	t.Run("issuer name longer than 80 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name:  strings.Repeat("A", 81),
				TaxID: &tax.Identity{Country: "IT", Code: "01234567897"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer name must be at most 80 characters")
	})

	t.Run("issuer person surname longer than 60 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				People: []*org.Person{
					{Name: &org.Name{Given: "Mario", Surname: strings.Repeat("R", 61)}},
				},
				TaxID: &tax.Identity{Country: "IT", Code: "01234567897"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer person given name and surname must be at most 60 characters each")
	})

	t.Run("TZ without an issuer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, sdi.ExtCodeIssuerTypeThirdParty)
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "issuer is required when the issuer type is TZ")
	})

	t.Run("CC with an issuer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, sdi.ExtCodeIssuerTypeCustomer)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name:  "Fatturazione Terzi S.r.l.",
				TaxID: &tax.Identity{Country: "IT", Code: "01234567897"},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "ordering issuer must be removed: the customer issued this invoice (issuer type CC, always set for TD16-TD20, TD22, TD23, TD28)")
	})

	t.Run("issuer with the customer's tax ID", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		customer := *inv.Customer
		inv.Ordering = &bill.Ordering{Issuer: &customer}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "ordering issuer must not be the customer: remove it and set the issuer type to CC")
	})

	t.Run("issuer with the customer's fiscal code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		fc := &org.Identity{Key: it.IdentityKeyFiscalCode, Code: "RSSMRA80A01H501U"}
		inv.Customer.Identities = append(inv.Customer.Identities, fc)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{Name: "Mario Rossi", Identities: []*org.Identity{fc}},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "ordering issuer must not be the customer")
	})

	// A company's codice fiscale is its partita IVA.
	t.Run("issuer whose fiscal code is the customer's VAT number", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name:       "Test Customer",
				Identities: []*org.Identity{{Key: it.IdentityKeyFiscalCode, Code: inv.Customer.TaxID.Code}},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "ordering issuer must not be the customer")
	})

	t.Run("TD17 with an explicit TZ and an issuer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(tax.TagSelfBilled, sdi.TagImport)
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyIssuerType, sdi.ExtCodeIssuerTypeThirdParty)
		inv.Ordering = &bill.Ordering{
			Issuer: &org.Party{
				Name:  "Fatturazione Terzi S.r.l.",
				TaxID: &tax.Identity{Country: "IT", Code: "01234567897"},
			},
		}
		require.NoError(t, inv.Calculate())
		assert.Equal(t, "TD17", inv.Tax.Ext.Get(sdi.ExtKeyDocumentType).String())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "ordering issuer must be removed: the customer issued this invoice (issuer type CC, always set for TD16-TD20, TD22, TD23, TD28)")
	})

	t.Run("despatch with deferred tag and valid additional data", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					Code:      "12345",
					IssueDate: cal.NewDate(2022, 1, 1),
					Reason:    "Partial shipment",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("despatch with deferred tag but missing code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					IssueDate: cal.NewDate(2022, 1, 1),
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		// Code validation is handled by base document reference rules
		assert.ErrorContains(t, err, "document reference code is required")
	})

	t.Run("despatch with deferred tag but missing issue date", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					Code: "12345",
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "despatch issue date is required")
	})

	t.Run("multiple despatch documents with deferred tag", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					Code:      "12345",
					IssueDate: cal.NewDate(2022, 1, 1),
				},
				{
					Code:      "67890",
					IssueDate: cal.NewDate(2022, 1, 2),
				},
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("multiple despatch with one invalid", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				{
					Code:      "12345",
					IssueDate: cal.NewDate(2022, 1, 1),
				},
				{
					Code: "67890",
					// Missing IssueDate
				},
			},
		}
		require.NoError(t, inv.Calculate())
		err := rules.Validate(inv)
		assert.ErrorContains(t, err, "despatch issue date is required")
	})

	t.Run("nil despatch document", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{
			Despatch: []*org.DocumentRef{
				nil,
			},
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("ordering without despatch", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Ordering = &bill.Ordering{
			Code: "ORDER-123",
		}
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})

	t.Run("no ordering", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		require.NoError(t, inv.Calculate())
		require.NoError(t, rules.Validate(inv))
	})
}

// The 20-character boundary of FatturaPA's String20Type.
const (
	twenty     = "SAMPLE-1234567890123"
	twentyOne  = "SAMPLE-12345678901234"
	codeOf20   = "12345678901234567890"
	codeOf21   = "123456789012345678901"
	seriesName = "SAMPLE"
)

func TestSelfIssuedInvoiceParties(t *testing.T) {
	const sameParty = "supplier and customer must be the same party for document types TD21 and TD27"

	t.Run("TD27 issued to the supplier itself", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(tax.TagSelfBilled)
		inv.Customer.TaxID = &tax.Identity{Country: "IT", Code: inv.Supplier.TaxID.Code}
		require.NoError(t, inv.Calculate())
		assert.Equal(t, "TD27", inv.Tax.Ext.Get(sdi.ExtKeyDocumentType).String())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("TD21 issued to the supplier itself", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(tax.TagSelfBilled, sdi.TagCeilingExceeded)
		inv.Customer.TaxID = &tax.Identity{Country: "IT", Code: inv.Supplier.TaxID.Code}
		require.NoError(t, inv.Calculate())
		assert.Equal(t, "TD21", inv.Tax.Ext.Get(sdi.ExtKeyDocumentType).String())
		assert.NoError(t, rules.Validate(inv))
	})

	// A company's codice fiscale is its partita IVA.
	t.Run("TD27 customer identified by the supplier's VAT number as fiscal code", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(tax.TagSelfBilled)
		inv.Customer.TaxID = &tax.Identity{Country: "IT"}
		inv.Customer.Identities = []*org.Identity{{Key: it.IdentityKeyFiscalCode, Code: inv.Supplier.TaxID.Code}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("self-billed with a different customer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(tax.TagSelfBilled)
		require.NoError(t, inv.Calculate())
		assert.Equal(t, "TD27", inv.Tax.Ext.Get(sdi.ExtKeyDocumentType).String())
		assert.ErrorContains(t, rules.Validate(inv), sameParty)
	})

	t.Run("explicit TD21 with a different customer", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		require.NoError(t, inv.Calculate())
		inv.Tax.Ext = inv.Tax.Ext.Set(sdi.ExtKeyDocumentType, "TD21")
		assert.ErrorContains(t, rules.Validate(inv), sameParty)
	})
}

func TestDocumentNumberLength(t *testing.T) {
	t.Run("numbers of 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Series = seriesName
		inv.Code = "1234567890123"
		inv.Preceding = []*org.DocumentRef{{Code: codeOf20, IssueDate: cal.NewDate(2022, 6, 1)}}
		inv.Ordering = &bill.Ordering{Purchases: []*org.DocumentRef{{Code: codeOf20}}}
		inv.Supplier.Registration = &org.Registration{Office: "RM", Entry: codeOf20}
		require.NoError(t, inv.Calculate())
		assert.Equal(t, twenty, inv.Series.Join(inv.Code).String())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("invoice number over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Series = seriesName
		inv.Code = "12345678901234"
		require.NoError(t, inv.Calculate())
		require.Equal(t, twentyOne, inv.Series.Join(inv.Code).String())
		assert.ErrorContains(t, rules.Validate(inv), "invoice number (series and code) must be 20 ASCII characters or fewer")
	})

	t.Run("invoice code over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Code = codeOf21
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "invoice number (series and code) must be 20 ASCII characters or fewer")
	})

	t.Run("preceding number over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Preceding = []*org.DocumentRef{{Series: seriesName, Code: "12345678901234"}}
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "preceding document number and item reference must be 20 ASCII characters or fewer")
	})

	t.Run("preceding item reference over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Preceding = []*org.DocumentRef{{
			Code:       "FT-1",
			Identities: []*org.Identity{{Key: org.IdentityKeyItem, Code: codeOf21}},
		}}
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "preceding document number and item reference must be 20 ASCII characters or fewer")
	})

	t.Run("first of two item references over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Preceding = []*org.DocumentRef{{
			Code: "FT-1",
			Identities: []*org.Identity{
				{Key: org.IdentityKeyItem, Code: codeOf21},
				{Key: org.IdentityKeyItem, Code: "1"},
			},
		}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("second item reference over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Preceding = []*org.DocumentRef{{
			Code: "FT-1",
			Identities: []*org.Identity{
				{Key: org.IdentityKeyItem, Code: "1"},
				{Key: org.IdentityKeyItem, Code: codeOf21},
			},
		}}
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "preceding document number and item reference must be 20 ASCII characters or fewer")
	})

	t.Run("ordering number over 20 characters", func(t *testing.T) {
		for name, ordering := range map[string]*bill.Ordering{
			"purchase":  {Purchases: []*org.DocumentRef{{Code: codeOf21}}},
			"contract":  {Contracts: []*org.DocumentRef{{Code: codeOf21}}},
			"tender":    {Tender: []*org.DocumentRef{{Code: codeOf21}}},
			"receiving": {Receiving: []*org.DocumentRef{{Code: codeOf21}}},
		} {
			inv := testInvoiceStandard(t)
			inv.Ordering = ordering
			require.NoError(t, inv.Calculate())
			assert.ErrorContains(t, rules.Validate(inv), "ordering document numbers and item references must be 20 ASCII characters or fewer", name)
		}
	})

	t.Run("despatch item reference over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{Despatch: []*org.DocumentRef{{
			Code:       "DDT-1",
			IssueDate:  cal.NewDate(2022, 6, 1),
			Identities: []*org.Identity{{Key: org.IdentityKeyItem, Code: codeOf21}},
		}}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("despatch number over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.SetTags(sdi.TagDeferred)
		inv.Ordering = &bill.Ordering{Despatch: []*org.DocumentRef{{Code: codeOf21, IssueDate: cal.NewDate(2022, 6, 1)}}}
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "ordering document numbers and item references must be 20 ASCII characters or fewer")
	})

	t.Run("registration entry over 20 characters", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Registration = &org.Registration{Office: "RM", Entry: codeOf21}
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "supplier registration entry must be 20 ASCII characters or fewer")
	})

	t.Run("registration entry outside ASCII", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Supplier.Registration = &org.Registration{Office: "RM", Entry: "N°123456"}
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "supplier registration entry must be 20 ASCII characters or fewer")
	})

	t.Run("simplified invoice with long ordering and preceding numbers", func(t *testing.T) {
		inv := testInvoiceSimplified(t)
		inv.Preceding = []*org.DocumentRef{{Code: codeOf21}}
		inv.Ordering = &bill.Ordering{Purchases: []*org.DocumentRef{{Code: codeOf21}}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("simplified note with a long item reference", func(t *testing.T) {
		inv := testInvoiceSimplified(t)
		inv.Type = bill.InvoiceTypeCreditNote
		inv.Preceding = simplifiedPreceding()
		inv.Preceding[0].Identities = []*org.Identity{{Key: org.IdentityKeyItem, Code: codeOf21}}
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("simplified note with a preceding number over 20 characters", func(t *testing.T) {
		inv := testInvoiceSimplified(t)
		inv.Type = bill.InvoiceTypeCreditNote
		inv.Preceding = simplifiedPreceding()
		inv.Preceding[0].Code = codeOf21
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "simplified invoice preceding number must be 20 ASCII characters or fewer")
	})
}

func TestItemUnitLabelValidation(t *testing.T) {
	tests := []struct {
		label string
		valid bool
	}{
		{"CONF", true},
		{"CONFEZIONE", true},
		{"confezioni da 6", false},
		{"箱", false},
		{"A\x00B", false},
		{"A\tB", true},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			inv := testInvoiceStandard(t)
			inv.Lines[0].Item.Meta = cbc.Meta{sdi.MetaKeyUnitLabel: tt.label}
			require.NoError(t, inv.Calculate())
			err := rules.Validate(inv)
			if tt.valid {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, "item unit label must be 1 to 10 Basic Latin characters")
		})
	}
}

func TestDiscountAndChargeReasonValidation(t *testing.T) {
	tests := []struct {
		name    string
		reason  string
		withVAT bool
		valid   bool
	}{
		{"Latin-1 reason with VAT", "Sconto fedeltà", true, true},
		{"reason of 1000 characters with VAT", strings.Repeat("a", 1000), true, true},
		{"reason outside Latin-1 without VAT", "Sconto – VIP", false, true},
		{"reason outside Latin-1 with VAT", "Sconto – VIP", true, false},
		{"reason over 1000 characters with VAT", strings.Repeat("a", 1001), true, false},
	}
	for _, tt := range tests {
		t.Run("discount: "+tt.name, func(t *testing.T) {
			inv := testInvoiceStandard(t)
			d := &bill.Discount{Reason: tt.reason, Amount: num.MakeAmount(100, 2)}
			if tt.withVAT {
				d.Taxes = inv.Lines[0].Taxes
			}
			inv.Discounts = []*bill.Discount{d}
			require.NoError(t, inv.Calculate())
			err := rules.Validate(inv)
			if tt.valid {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, "discount reason must be at most 1000 Latin-1 characters when the discount has VAT")
		})
		t.Run("charge: "+tt.name, func(t *testing.T) {
			inv := testInvoiceStandard(t)
			c := &bill.Charge{Reason: tt.reason, Amount: num.MakeAmount(100, 2)}
			if tt.withVAT {
				c.Taxes = inv.Lines[0].Taxes
			}
			inv.Charges = []*bill.Charge{c}
			require.NoError(t, inv.Calculate())
			err := rules.Validate(inv)
			if tt.valid {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, "charge reason must be at most 1000 Latin-1 characters when the charge has VAT")
		})
	}
}

func TestStampDutyReasonValidation(t *testing.T) {
	vat := tax.Set{{Category: tax.CategoryVAT, Rate: "general"}}
	stampDuty := func() []*bill.Charge {
		return []*bill.Charge{
			{Key: bill.ChargeKeyStampDuty, Reason: "Bollo – cliente", Amount: num.MakeAmount(200, 2), Taxes: vat},
		}
	}

	t.Run("ordinary invoice with a stamp duty reason outside Latin-1", func(t *testing.T) {
		inv := testInvoiceStandard(t)
		inv.Charges = stampDuty()
		require.NoError(t, inv.Calculate())
		assert.NoError(t, rules.Validate(inv))
	})

	t.Run("simplified invoice with a stamp duty reason outside Latin-1", func(t *testing.T) {
		inv := testInvoiceSimplified(t)
		inv.Charges = stampDuty()
		require.NoError(t, inv.Calculate())
		assert.ErrorContains(t, rules.Validate(inv), "simplified invoice stamp duty reason must be at most 1000 Latin-1 characters")
	})
}
