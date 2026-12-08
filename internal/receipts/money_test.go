package receipts

import "testing"

func TestParsePesos(t *testing.T) {
	good := map[string]Centavos{
		"0": 0, "1": 100, "1.5": 150, "1,234.56": 123456, "₱ 1,000": 100000, ".75": 75, "PHP 12.30": 1230,
	}
	for in, want := range good {
		got, err := ParsePesos(in)
		if err != nil || got != want {
			t.Errorf("ParsePesos(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "1.234", "-5", "abc", "1e3", "99999999999999"} {
		if _, err := ParsePesos(bad); err == nil {
			t.Errorf("ParsePesos(%q) should fail", bad)
		}
	}
}

func TestFormatPesos(t *testing.T) {
	cases := map[Centavos]string{0: "0.00", 5: "0.05", 123456: "1,234.56", 100000000: "1,000,000.00", -150: "-1.50"}
	for in, want := range cases {
		if got := FormatPesos(in); got != want {
			t.Errorf("FormatPesos(%d) = %q; want %q", in, got, want)
		}
	}
	if got := PlainPesos(123456); got != "1234.56" {
		t.Errorf("PlainPesos = %q", got)
	}
}

func TestQuantityAndRate(t *testing.T) {
	q, err := ParseQuantity("2.5")
	if err != nil || q != 2500 {
		t.Fatalf("ParseQuantity(2.5) = %d, %v", q, err)
	}
	if FormatQuantity(2500) != "2.5" || FormatQuantity(3000) != "3" || FormatQuantity(1) != "0.001" {
		t.Errorf("FormatQuantity wrong: %s %s %s", FormatQuantity(2500), FormatQuantity(3000), FormatQuantity(1))
	}
	if _, err := ParseQuantity("1.2345"); err == nil {
		t.Error("four decimals should be refused")
	}
	r, err := ParseRate("12%")
	if err != nil || r != 1200 {
		t.Fatalf("ParseRate(12%%) = %d, %v", r, err)
	}
	if FormatRate(1200) != "12%" || FormatRate(250) != "2.5%" {
		t.Errorf("FormatRate wrong: %s %s", FormatRate(1200), FormatRate(250))
	}
	if _, err := ParseRate("101"); err == nil {
		t.Error("over 100% should be refused")
	}
}

func TestVATArithmetic(t *testing.T) {
	// 12% of 1,000.00 is 120.00; 12% of 0.04 is 0.0048 → 0.00; of 0.05 → 0.006 → 0.01.
	if ApplyRate(100000, 1200) != 12000 || ApplyRate(4, 1200) != 0 || ApplyRate(5, 1200) != 1 {
		t.Error("ApplyRate rounding wrong")
	}
	// 1,120.00 inclusive of 12% is 1,000.00 net.
	if NetOfVAT(112000, 1200) != 100000 {
		t.Errorf("NetOfVAT(1120) = %d", NetOfVAT(112000, 1200))
	}
	// Net plus VAT always adds back to the gross, for every gross up to ₱100.
	for gross := Centavos(0); gross <= 10000; gross++ {
		net := NetOfVAT(gross, 1200)
		if vat := gross - net; vat < 0 || net+vat != gross {
			t.Fatalf("gross %d split badly: net %d", gross, net)
		}
	}
}

func TestNormaliseTIN(t *testing.T) {
	cases := map[string]string{
		"123456789":         "123-456-789-000",
		"123-456-789-001":   "123-456-789-001",
		"123 456 789 00000": "123-456-789-00000",
		"":                  "",
	}
	for in, want := range cases {
		got, err := NormaliseTIN(in)
		if err != nil || got != want {
			t.Errorf("NormaliseTIN(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"12345", "123-456-789-0", "12a456789"} {
		if _, err := NormaliseTIN(bad); err == nil {
			t.Errorf("NormaliseTIN(%q) should fail", bad)
		}
	}
}
