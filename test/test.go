// Package test provides tools for testing the library both manually as well as
// helpers for writing test code.
package test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/invopop/gobl"
	fatturapa "github.com/invopop/gobl.it.sdi"
	"github.com/invopop/gobl/bill"
	"github.com/invopop/gobl/l10n"
	"github.com/invopop/gobl/schema"
	"github.com/invopop/xmldsig"
	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xsd"
)

const (
	certificateFile     = "test.p12"
	certificatePassword = "invopop"

	// PathGOBLFatturaPA is the path to the test data for the GOBL FatturaPA
	PathGOBLFatturaPA = "gobl.fatturapa"

	// PathFatturaPAGOBL is the path to the test data for the FatturaPA GOBL
	PathFatturaPAGOBL = "fatturapa.gobl"

	// PathInvalid is the path to the test data for the invalid FatturaPA
	PathInvalid = "invalid"

	// PathNotifications is the path to the official SDI notification examples
	PathNotifications = "notifications"
)

// UpdateOut is a flag that can be set to update example files in test/data and test/data/out
var UpdateOut = flag.Bool("update", false, "Update the example files in test/data and test/data/out")

// ConvertFromGOBL takes the GOBL test data and converts into an ordinary
// FatturaPA invoice
func ConvertFromGOBL(env *gobl.Envelope, opts ...fatturapa.Option) (*fatturapa.Invoice, error) {
	return fatturapa.ConvertInvoice(env, opts...)
}

// ConvertToGOBL takes the XML test data and converts into a GOBL envelope
func ConvertToGOBL(doc []byte) (*gobl.Envelope, error) {

	env, err := fatturapa.Parse(doc)
	if err != nil {
		return nil, err
	}

	return env, nil
}

// GetDataPath returns the path where test can find data files
// to be used in tests
func GetDataPath(path string) string {
	return getRootFolder() + "/test/data/" + "/" + path + "/"
}

// ModifyInvoice takes a GOBL envelope and modifies the invoice
func ModifyInvoice(env *gobl.Envelope, modifyFunc func(*bill.Invoice)) {
	inv, ok := env.Extract().(*bill.Invoice)
	if !ok {
		panic("error extracting invoice")
	}

	modifyFunc(inv)

	doc, err := schema.NewObject(inv)
	if err != nil {
		panic(err)
	}

	env.Document = doc
}

// LoadTestFile loads a test file from the test/data folder as a GOBL envelope
func LoadTestFile(file string, testPath string) *gobl.Envelope {
	path := filepath.Join(GetDataPath(testPath), file)
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}

	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(f); err != nil {
		panic(err)
	}

	out, err := gobl.Parse(buf.Bytes())
	if err != nil {
		panic(err)
	}

	var env *gobl.Envelope
	switch doc := out.(type) {
	case *gobl.Envelope:
		env = doc
	default:
		env = gobl.NewEnvelope()
		if err := env.Insert(doc); err != nil {
			panic(err)
		}
	}

	if err := env.Calculate(); err != nil {
		panic(err)
	}

	if err := env.Validate(); err != nil {
		panic(err)
	}

	if *UpdateOut {
		data, err := json.MarshalIndent(env, "", "\t")
		if err != nil {
			panic(err)
		}

		if err := os.WriteFile(path, data, 0644); err != nil {
			panic(err)
		}
	}

	return env
}

// LoadSchema loads a XSD schema for validating XML documents
func LoadSchema() (*xsd.Schema, error) {
	return loadSchema("Schema_VFPR12_v1.2.4.xsd")
}

// LoadSimplifiedSchema loads the XSD schema for validating simplified invoices
func LoadSimplifiedSchema() (*xsd.Schema, error) {
	return loadSchema("Schema_VFSM10_v1.0.3.xsd")
}

func loadSchema(name string) (*xsd.Schema, error) {
	ctx := context.Background()
	collector := helium.NewErrorCollector(ctx, helium.ErrorLevelNone)
	schema, err := xsd.NewCompiler().
		FS(helium.PermissiveFS()).
		ErrorHandler(collector).
		CompileFile(ctx, filepath.Join("schemas", name))
	if err != nil {
		return nil, errors.Join(append(collector.Errors(), err)...)
	}
	return schema, nil
}

// LoadOptions loads the options for the test
func LoadOptions() []fatturapa.Option {
	cert, err := loadCertificate()
	if err != nil {
		panic(err)
	}
	transmitter := &fatturapa.Transmitter{
		CountryCode: string(l10n.IT),
		TaxID:       "01234567890",
	}

	// Set a fixed time to get deterministic signatures
	ts, _ := time.Parse(time.RFC3339, "2022-02-01T04:00:00Z")
	return []fatturapa.Option{
		fatturapa.WithCertificate(cert),
		fatturapa.WithTransmitterData(transmitter),
		fatturapa.WithCurrentTime(ts),
	}
}

// LoadOptionsWithoutTransmitter loads the options for the test without a transmitter
func LoadOptionsWithoutTransmitter() []fatturapa.Option {
	cert, err := loadCertificate()
	if err != nil {
		panic(err)
	}

	// Set a fixed time to get deterministic signatures
	ts, _ := time.Parse(time.RFC3339, "2022-02-01T04:00:00Z")
	return []fatturapa.Option{
		fatturapa.WithCertificate(cert),
		fatturapa.WithCurrentTime(ts),
	}
}

// ValidateXML validates an XML document against a XSD schema
func ValidateXML(schema *xsd.Schema, doc []byte) []error {
	ctx := context.Background()
	xmlDoc, err := helium.NewParser().Parse(ctx, doc)
	if err != nil {
		return []error{err}
	}

	collector := helium.NewErrorCollector(ctx, helium.ErrorLevelNone)
	if err := xsd.NewValidator(schema).ErrorHandler(collector).Validate(ctx, xmlDoc); err != nil {
		if errs := collector.Errors(); len(errs) > 0 {
			return errs
		}
		return []error{err}
	}

	return nil
}

func loadCertificate() (*xmldsig.Certificate, error) {
	certificatesPath := getRootFolder() + "/test/certificates/"

	f := path.Join(certificatesPath, certificateFile)
	return xmldsig.LoadCertificate(f, certificatePassword)
}

func getRootFolder() string {
	cwd, _ := os.Getwd()

	for !isRootFolder(cwd) {
		cwd = removeLastEntry(cwd)
	}

	return cwd
}

func isRootFolder(dir string) bool {
	files, _ := os.ReadDir(dir)

	for _, file := range files {
		if file.Name() == "go.mod" {
			return true
		}
	}

	return false
}

func removeLastEntry(dir string) string {
	lastEntry := "/" + filepath.Base(dir)
	i := strings.LastIndex(dir, lastEntry)
	return dir[:i]
}
