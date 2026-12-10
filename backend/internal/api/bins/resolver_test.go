package bins

import "testing"

func TestIssuerKeyFromName(t *testing.T) {
	cases := map[string]string{
		"TURKIYE GARANTI BANKASI, A.S.":                 "garanti",
		"YAPI VE KREDI BANKASI":                         "yapikredi",
		"TURKIYE IS BANKASI":                            "isbank",
		"T.C. ZIRAAT BANKASI":                           "ziraat",
		"ZIRAAT KATILIM BANKASI":                        "ziraatkatilim",
		"TURKIYE VAKIFLAR BANKASI T.A.O.":               "vakifbank",
		"VAKIF KATILIM BANKASI A.S":                     "vakifkatilim",
		"TURKIYE FINANS KATILIM BANKASI":                "turkiyefinans",
		"TURK EKONOMI BANKASI":                          "teb",
		"QNB BANK A.S":                                  "qnb",
		"ING BANK":                                      "ing",
		"KUVEYT TURK KATILIM BANKASI":                   "kuveytturk",
		"DC BKM - TEB":                                  "teb",
		"TURK ELEKTRONIK PARA A S":                      "param",
		"PAPARA ELEKTRONIK PARA VE ODEME HIZMETLERI AS": "papara",
		"BOOKING HOLDING":                               "", // "ING" kelime sınırı olmadan eşleşmemeli
	}
	for in, want := range cases {
		if got := IssuerKeyFromName(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestDetectBrand(t *testing.T) {
	cases := map[string]string{
		"4508034508034509": "visa", "5400360000000003": "mastercard", "2223000048400011": "mastercard",
		"9792020000000001": "troy", "371449635398431": "amex", "6011111111111117": "discover", "3530111333300000": "jcb",
	}
	for pan, want := range cases {
		if got := DetectBrand(pan); got != want {
			t.Errorf("%s: got %q want %q", pan, got, want)
		}
	}
}

func TestResolveKnownAndUnknown(t *testing.T) {
	ix := NewIndex()
	ix.Replace([]Entry{
		{BIN: "540667", Brand: "mastercard", CardType: "credit", IssuerKey: "garanti", IssuerName: "GARANTI", Country: "TR"},
		{BIN: "54066975", Brand: "mastercard", CardType: "debit", IssuerKey: "garanti", Country: "TR"}, // 8 hane önceliklidir
		{BIN: "411111", Brand: "visa", CardType: "credit", IssuerKey: "chase", Country: "US"},
	})
	if i := ix.Resolve("5406697500001173"); !i.Known || i.Type != "debit" || i.Origin != "domestic" || i.IssuerKey != "garanti" {
		t.Errorf("8 haneli eşleşme beklenirdi: %+v", i)
	}
	if i := ix.Resolve("5406670000001173"); i.Type != "credit" {
		t.Errorf("6 haneli eşleşme beklenirdi: %+v", i)
	}
	if i := ix.Resolve("4111111111111111"); i.Origin != "foreign" {
		t.Errorf("yabancı kart beklenirdi: %+v", i)
	}
	if i := ix.Resolve("4508034508034509"); i.Known || i.Brand != "visa" {
		t.Errorf("bilinmeyen BIN marka tahmini beklenirdi: %+v", i)
	}
}

func TestSeedParses(t *testing.T) {
	if len(seedCSV) < 1000 {
		t.Fatal("seed dosyası boş")
	}
}
