package fatturapa_test

import (
	"testing"

	"github.com/invopop/gobl.it.sdi/test"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/num"
	"github.com/invopop/gobl/pay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPaymentsSimple(t *testing.T) {
	t.Run("should contain the supplier party info", func(t *testing.T) {
		env := test.LoadTestFile("invoice-simple.json", test.PathGOBLFatturaPA)
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		dp := doc.Body[0].PaymentsData[0]

		require.NotNil(t, dp)
		assert.Equal(t, "TP02", dp.Conditions)
		assert.Len(t, dp.Payments, 1)
		assert.Equal(t, "MP08", dp.Payments[0].Method)
		assert.Equal(t, "1388.40", dp.Payments[0].Amount)
	})
}

func TestPaymentsSimpleIBAN(t *testing.T) {
	t.Run("should contain the supplier party info", func(t *testing.T) {
		env := test.LoadTestFile("invoice-simple-iban.json", test.PathGOBLFatturaPA)
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		dp := doc.Body[0].PaymentsData[0]

		require.NotNil(t, dp)
		assert.Equal(t, "TP02", dp.Conditions)
		assert.Len(t, dp.Payments, 1)
		assert.Equal(t, "MP05", dp.Payments[0].Method)
		assert.Equal(t, "1388.40", dp.Payments[0].Amount)
		assert.Equal(t, "IT60X0542811101000000123456", dp.Payments[0].IBAN)
		assert.Equal(t, "BCITITMM", dp.Payments[0].BIC)
	})
}

// ModifyInvoice skips validation, so these documents reach the converter even
// though the addon rule rejects them.
func TestPaymentsDueDateWithoutAmount(t *testing.T) {
	t.Run("should reject a single due date without amount", func(t *testing.T) {
		env := test.LoadTestFile("invoice-irpef.json", test.PathGOBLFatturaPA)
		test.ModifyInvoice(env, func(inv *bill.Invoice) {
			inv.Payment.Terms.DueDates = inv.Payment.Terms.DueDates[:1]
			inv.Payment.Terms.DueDates[0].Amount = nil
		})
		_, err := test.ConvertFromGOBL(env)
		assert.ErrorContains(t, err, "due date 0 has no amount")
	})

	t.Run("should reject one of several due dates without amount", func(t *testing.T) {
		env := test.LoadTestFile("invoice-irpef.json", test.PathGOBLFatturaPA)
		test.ModifyInvoice(env, func(inv *bill.Invoice) {
			inv.Payment.Terms.DueDates[1].Amount = nil
		})
		_, err := test.ConvertFromGOBL(env)
		assert.ErrorContains(t, err, "due date 1 has no amount")
	})
}

func TestPayments(t *testing.T) {
	t.Run("multiple due dates", func(t *testing.T) {
		env := test.LoadTestFile("invoice-irpef.json", test.PathGOBLFatturaPA)
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		dp := doc.Body[0].PaymentsData[0]

		require.NotNil(t, dp)
		assert.Equal(t, "TP01", dp.Conditions)
		assert.Len(t, dp.Payments, 2)
		assert.Equal(t, "MP05", dp.Payments[0].Method)
		assert.Equal(t, "2023-03-02", dp.Payments[0].DueDate)
		assert.Equal(t, "500.00", dp.Payments[0].Amount)
		assert.Equal(t, "MP05", dp.Payments[1].Method)
		assert.Equal(t, "2023-04-02", dp.Payments[1].DueDate)
		assert.Equal(t, "544.40", dp.Payments[1].Amount)
	})

	t.Run("advance payment", func(t *testing.T) {
		env := test.LoadTestFile("invoice-hotel-private.json", test.PathGOBLFatturaPA)
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		dp := doc.Body[0].PaymentsData[0]

		require.NotNil(t, dp)
		assert.Equal(t, "TP03", dp.Conditions)
		assert.Len(t, dp.Payments, 1)
		assert.Equal(t, "MP08", dp.Payments[0].Method)
		assert.Equal(t, "29.00", dp.Payments[0].Amount)
	})

	t.Run("prepaid", func(t *testing.T) {
		env := test.LoadTestFile("invoice-hotel.json", test.PathGOBLFatturaPA)
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		dp := doc.Body[0].PaymentsData[0]

		require.NotNil(t, dp)
		assert.Equal(t, "TP02", dp.Conditions)
		assert.Len(t, dp.Payments, 1)
		assert.Equal(t, "MP08", dp.Payments[0].Method)
		assert.Equal(t, "241.00", dp.Payments[0].Amount)
	})

	t.Run("prepaid with payment instructions", func(t *testing.T) {
		env := test.LoadTestFile("invoice-hotel.json", test.PathGOBLFatturaPA)
		test.ModifyInvoice(env, func(inv *bill.Invoice) {
			inv.Payment.Instructions = &pay.Instructions{Key: pay.MeansKeyCreditTransfer}
		})
		require.NoError(t, env.Calculate())
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		require.Len(t, doc.Body[0].PaymentsData, 1)
		dp := doc.Body[0].PaymentsData[0]
		assert.Equal(t, "TP02", dp.Conditions)
		require.Len(t, dp.Payments, 1)
		assert.Equal(t, "MP08", dp.Payments[0].Method)
		assert.Equal(t, "241.00", dp.Payments[0].Amount)
	})

	t.Run("prepaid with several payment methods", func(t *testing.T) {
		env := test.LoadTestFile("invoice-hotel.json", test.PathGOBLFatturaPA)
		test.ModifyInvoice(env, func(inv *bill.Invoice) {
			inv.Payment.Advances = []*pay.Record{
				{Key: pay.MeansKeyCard, Description: "Card payment", Amount: num.MakeAmount(20000, 2)},
				{Key: pay.MeansKeyCash, Description: "Cash payment", Amount: num.MakeAmount(4100, 2)},
			}
		})
		require.NoError(t, env.Calculate())
		doc, err := test.ConvertFromGOBL(env)
		require.NoError(t, err)

		require.Len(t, doc.Body[0].PaymentsData, 1)
		dp := doc.Body[0].PaymentsData[0]
		assert.Equal(t, "TP02", dp.Conditions)
		require.Len(t, dp.Payments, 2)
		assert.Equal(t, "MP08", dp.Payments[0].Method)
		assert.Equal(t, "200.00", dp.Payments[0].Amount)
		assert.Equal(t, "MP01", dp.Payments[1].Method)
		assert.Equal(t, "41.00", dp.Payments[1].Amount)
	})
}
