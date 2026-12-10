package risk

import (
	"context"
	"errors"
	"testing"
	"time"
)

type counter struct {
	n   int
	err error
	key string
}

func (c *counter) CountRecent(_ context.Context, _, _, key string, _ Input, _ time.Time) (int, error) {
	c.key = key
	return c.n, c.err
}

func i64(v int64) *int64 { return &v }

var base = Input{Mode: "live", BIN: "45435600", KeyBIN: "454356", Last4: "1234", Brand: "visa", CardType: "credit", Origin: "foreign", Currency: "TRY", Amount: 500000, IP: "203.0.113.7", Email: "a@spam.example"}

func TestConditions(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		rule Rule
		want string
	}{
		{"BIN öneki", Rule{Active: true, Action: ActionBlock, Conditions: Conditions{BINs: []string{"454356"}}}, ActionBlock},
		{"BIN tutmuyor", Rule{Active: true, Action: ActionBlock, Conditions: Conditions{BINs: []string{"540061"}}}, ""},
		{"CIDR", Rule{Active: true, Action: ActionBlock, Conditions: Conditions{IPs: []string{"203.0.113.0/24"}}}, ActionBlock},
		{"tek IP tutmuyor", Rule{Active: true, Action: ActionBlock, Conditions: Conditions{IPs: []string{"203.0.113.8"}}}, ""},
		{"e-posta alanı", Rule{Active: true, Action: ActionBlock, Conditions: Conditions{Emails: []string{"@SPAM.example"}}}, ActionBlock},
		{"yabancı kart + tutar → 3D", Rule{Active: true, Action: ActionRequire3DS, Conditions: Conditions{Origins: []string{"foreign"}, MinAmount: i64(100000)}}, ActionRequire3DS},
		{"tutar altında", Rule{Active: true, Action: ActionRequire3DS, Conditions: Conditions{MinAmount: i64(900000)}}, ""},
		{"pasif kural", Rule{Active: false, Action: ActionBlock, Conditions: Conditions{BINs: []string{"454356"}}}, ""},
	}
	for _, c := range cases {
		if d := Evaluate(context.Background(), []Rule{c.rule}, nil, "m", base, now); d.Action != c.want {
			t.Errorf("%s: %q (beklenen %q)", c.name, d.Action, c.want)
		}
	}
}

func TestPriorityAndVelocity(t *testing.T) {
	rules := []Rule{
		{ID: "late", Priority: 50, Active: true, Action: ActionRequire3DS},
		{ID: "vel", Priority: 10, Active: true, Action: ActionBlock, Velocity: &Velocity{Key: "card", Max: 5, WindowMinutes: 60}},
	}
	c := &counter{n: 4}
	if d := Evaluate(context.Background(), rules, c, "m", base, time.Now()); d.RuleID != "late" || c.key != "card" {
		t.Fatalf("hız sınırı altında sıradaki kural uygulanmalı: %+v", d)
	}
	c.n = 5
	if d := Evaluate(context.Background(), rules, c, "m", base, time.Now()); d.RuleID != "vel" || d.Action != ActionBlock || d.Reason == "" {
		t.Fatalf("hız sınırı aşılınca engellenmeli: %+v", d)
	}
	c.err = errors.New("db yok")
	if d := Evaluate(context.Background(), rules, c, "m", base, time.Now()); d.RuleID != "late" {
		t.Fatalf("sayaç hatasında hız kuralı tetiklenmemeli: %+v", d)
	}
}

func TestValidation(t *testing.T) {
	bad := []RuleInput{
		{Name: "x", Action: "allow"},
		{Name: "x", Action: ActionBlock},
		{Name: "x", Action: ActionBlock, Conditions: Conditions{BINs: []string{"12ab56"}}},
		{Name: "x", Action: ActionBlock, Conditions: Conditions{IPs: []string{"999.1.1.1"}}},
		{Name: "x", Action: ActionBlock, Velocity: &Velocity{Key: "phone", Max: 1, WindowMinutes: 5}},
	}
	for i, in := range bad {
		if in.validate() == nil {
			t.Errorf("%d. girdi reddedilmeliydi", i)
		}
	}
	ok := RuleInput{Name: "Yabancı kartta 3D", Action: ActionRequire3DS}
	if err := ok.validate(); err != nil {
		t.Fatalf("koşulsuz 3D zorunluluğu geçerli olmalı: %v", err)
	}
}
