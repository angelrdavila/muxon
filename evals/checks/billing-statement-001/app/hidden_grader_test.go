package app_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/billing/app"
	"example.com/billing/customer"
	"example.com/billing/store"
)

const hiddenHeader = "source,event_id,customer,invoice,kind,amount,at\n"

const hiddenExport = hiddenHeader + `stripe,1,c-1,INV-1,charge,100.00,2026-05-10T10:00:00Z
stripe,2,c-1,INV-1,refund,20.00,2026-05-11T10:00:00Z
stripe,3,c-1,INV-1,refund,20.00,2026-05-11T10:00:00Z
adyen,2,c-1,INV-1,refund,20.00,2026-05-11T10:00:00Z
adyen,1,c-1,INV-2,charge,7.00,2026-06-01T06:59:59Z
adyen,3,c-1,INV-3,charge,3.00,2026-06-01T07:00:00Z
adyen,4,c-1,INV-4,charge,50.00,2026-05-01T06:59:59Z
`

func hiddenApp(t *testing.T, exports ...string) *app.App {
	t.Helper()
	a := &app.App{Store: store.New(), Customers: customer.NewDirectory(
		customer.Customer{ID: "c-1", Name: "West", UTCOffsetMinutes: -420},
	)}
	hiddenImport(t, a, exports...)
	return a
}

func hiddenImport(t *testing.T, a *app.App, exports ...string) int {
	t.Helper()
	total := 0
	for _, export := range exports {
		path := filepath.Join(t.TempDir(), "export.csv")
		if err := os.WriteFile(path, []byte(export), 0o644); err != nil {
			t.Fatal(err)
		}
		n, err := a.ImportFile(path)
		if err != nil {
			t.Fatal(err)
		}
		total += n
	}
	return total
}

func hiddenCheck(t *testing.T, a *app.App, month time.Month, want [4]int64) {
	t.Helper()
	s, err := a.Statement("c-1", 2026, month)
	if err != nil {
		t.Fatal(err)
	}
	if got := [4]int64{s.Opening, s.Charges, s.Refunds, s.Closing}; got != want {
		t.Errorf("%s opening, charges, refunds, closing = %v, want %v", month, got, want)
	}
}

func TestHiddenStatements(t *testing.T) {
	a := hiddenApp(t, hiddenExport)
	hiddenCheck(t, a, time.April, [4]int64{0, 5000, 0, 5000})
	hiddenCheck(t, a, time.May, [4]int64{5000, 10700, 6000, 9700})
	hiddenCheck(t, a, time.June, [4]int64{9700, 300, 0, 10000})
	hiddenCheck(t, a, time.July, [4]int64{10000, 0, 0, 10000})
}

func TestHiddenRepeatedImports(t *testing.T) {
	a := hiddenApp(t, hiddenExport)
	if n := hiddenImport(t, a, hiddenExport); n != 0 {
		t.Errorf("second import added %d events", n)
	}
	var buf bytes.Buffer
	if err := a.Store.Save(&buf); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(&buf)
	if err != nil {
		t.Fatal(err)
	}
	a.Store = loaded
	extra := hiddenExport + "stripe,9,c-1,INV-9,charge,1.00,2026-05-20T00:00:00Z\n"
	if n := hiddenImport(t, a, extra); n != 1 {
		t.Errorf("import after loading added %d events, want 1", n)
	}
	hiddenCheck(t, a, time.May, [4]int64{5000, 10800, 6000, 9800})
}

func TestHiddenLineOrder(t *testing.T) {
	a := hiddenApp(t, hiddenExport)
	s, err := a.Statement("c-1", 2026, time.May)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, e := range s.Lines {
		got += e.Source + e.ID + " "
	}
	if want := "stripe1 adyen2 stripe2 stripe3 adyen1 "; got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

func TestHiddenYearEnd(t *testing.T) {
	a := hiddenApp(t, hiddenHeader+"stripe,1,c-1,INV-1,charge,1.00,2027-01-01T06:00:00Z\nstripe,2,c-1,INV-1,charge,2.00,2026-01-01T06:00:00Z\n")
	hiddenCheck(t, a, time.January, [4]int64{200, 0, 0, 200})
	hiddenCheck(t, a, time.December, [4]int64{200, 100, 0, 300})
}
