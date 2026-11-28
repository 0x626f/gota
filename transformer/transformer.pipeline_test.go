package transformer

import (
	"errors"
	"strings"
	"testing"
)

func TestConvert_YAMLToJSON(t *testing.T) {
	got, err := Convert([]byte("name: api\nport: 8080\n"), FormatYAML, FormatJSON)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := string(got)
	if !strings.Contains(out, `"name": "api"`) {
		t.Fatalf("expected JSON name field, got %s", out)
	}
	if !strings.Contains(out, `"port": 8080`) {
		t.Fatalf("expected JSON port field, got %s", out)
	}
}

func TestTransformer_AppliesTransforms(t *testing.T) {
	transformer := New(
		Rename("name", "service"),
		Set("enabled", true),
		Delete([]string{"debug"}),
	)

	got, err := transformer.Transform([]byte(`{"name":"api","debug":true}`), FormatJSON, FormatYAML)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := string(got)
	if !strings.Contains(out, "service: api") {
		t.Fatalf("expected renamed field, got %s", out)
	}
	if !strings.Contains(out, "enabled: true") {
		t.Fatalf("expected set field, got %s", out)
	}
	if strings.Contains(out, "debug") {
		t.Fatalf("expected debug field to be deleted, got %s", out)
	}
}

func TestConvert_JSONToTOML(t *testing.T) {
	got, err := Convert([]byte(`{"name":"api","port":8080}`), FormatJSON, FormatTOML)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := string(got)
	if !strings.Contains(out, `name = 'api'`) && !strings.Contains(out, `name = "api"`) {
		t.Fatalf("expected TOML name field, got %s", out)
	}
	if !strings.Contains(out, "port = 8080") {
		t.Fatalf("expected TOML port field, got %s", out)
	}
}

func TestConvert_EnvToJSON(t *testing.T) {
	got, err := Convert([]byte("NAME=api\nPORT=8080\n"), FormatEnv, FormatJSON)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := string(got)
	if !strings.Contains(out, `"NAME": "api"`) {
		t.Fatalf("expected JSON NAME field, got %s", out)
	}
	if !strings.Contains(out, `"PORT": "8080"`) {
		t.Fatalf("expected JSON PORT field, got %s", out)
	}
}

func TestConvert_JSONToEnv(t *testing.T) {
	got, err := Convert([]byte(`{"NAME":"api","PORT":8080}`), FormatJSON, FormatEnv)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := string(got)
	if !strings.Contains(out, "NAME=api\n") {
		t.Fatalf("expected env NAME field, got %s", out)
	}
	if !strings.Contains(out, "PORT=8080\n") {
		t.Fatalf("expected env PORT field, got %s", out)
	}
}

func TestMap_RequiresTopLevelMap(t *testing.T) {
	_, err := New(Set("enabled", true)).Transform([]byte(`[1,2]`), FormatJSON, FormatYAML)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "expected map[string]any") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidate(t *testing.T) {
	payload := Payload{"env": "prod"}
	expected := errors.New("expected prod env")

	err := Validate(payload, func(v any) error {
		p, ok := v.(Payload)
		if !ok {
			return errors.New("expected payload")
		}
		if value, _ := p.Get("env"); value != "prod" {
			return expected
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err = Validate(payload, func(v any) error {
		p, ok := v.(Payload)
		if !ok {
			return errors.New("expected payload")
		}
		if value, _ := p.Get("env"); value != "dev" {
			return expected
		}
		return nil
	})
	if !errors.Is(err, expected) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestValidate_ReturnsConditionError(t *testing.T) {
	expected := errors.New("condition failed")

	err := Validate(Payload{"env": "prod"}, func(any) error {
		return expected
	})
	if !errors.Is(err, expected) {
		t.Fatalf("expected condition error, got %v", err)
	}
}

func TestRegex(t *testing.T) {
	err := Validate(Payload{"env": "prod"}, Regex(`"env"\s*:\s*"prod"`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegex_ReturnsErrorWhenPayloadDoesNotMatch(t *testing.T) {
	err := Validate(Payload{"env": "dev"}, Regex(`"env"\s*:\s*"prod"`, "production environment"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "violates production environment condition") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegex_ReturnsCompileError(t *testing.T) {
	err := Validate(Payload{"env": "prod"}, Regex(`[`))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "violates regex") || !strings.Contains(err.Error(), "invalid regex") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidationHelpers(t *testing.T) {
	tests := []struct {
		name      string
		value     any
		condition Condition
		wantError bool
	}{
		{name: "email", value: "user@example.com", condition: IsEmail()},
		{name: "email invalid", value: "no", condition: IsEmail(), wantError: true},
		{name: "eth address", value: "0x0000000000000000000000000000000000000000", condition: IsEthAddress()},
		{name: "eth address invalid", value: "no", condition: IsEthAddress(), wantError: true},
		{name: "solana address", value: "11111111111111111111111111111111", condition: IsSolanaAddress()},
		{name: "solana address invalid", value: "no", condition: IsSolanaAddress(), wantError: true},
		{name: "phone", value: "+14155552671", condition: IsPhoneNumber()},
		{name: "phone invalid", value: "no", condition: IsPhoneNumber(), wantError: true},
		{name: "string", value: "api", condition: IsString()},
		{name: "string invalid", value: 10, condition: IsString(), wantError: true},
		{name: "number", value: 10, condition: IsNumber()},
		{name: "number invalid", value: "api", condition: IsNumber(), wantError: true},
		{name: "ipv4", value: "192.168.1.1", condition: IsIPv4()},
		{name: "ipv4 invalid", value: "2001:db8::1", condition: IsIPv4(), wantError: true},
		{name: "ipv6", value: "2001:db8::1", condition: IsIPv6()},
		{name: "ipv6 invalid", value: "192.168.1.1", condition: IsIPv6(), wantError: true},
		{name: "nil", condition: IsString(), wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := Validate(test.value, test.condition)
			if test.wantError && err == nil {
				t.Fatal("expected error")
			}
			if !test.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestIsSolanaAddress(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantError bool
	}{
		{name: "system program", value: "11111111111111111111111111111111"},
		{name: "wrapped sol", value: "So11111111111111111111111111111111111111112"},
		{name: "too short", value: "1111111111111111111111111111111", wantError: true},
		{name: "too long", value: "111111111111111111111111111111111", wantError: true},
		{name: "invalid base58 zero", value: "01111111111111111111111111111111", wantError: true},
		{name: "invalid base58 uppercase o", value: "O1111111111111111111111111111111", wantError: true},
		{name: "surrounding whitespace", value: " 11111111111111111111111111111111", wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := Validate(test.value, IsSolanaAddress())
			if test.wantError && err == nil {
				t.Fatal("expected error")
			}
			if !test.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestIsEmail(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantError bool
	}{
		{name: "simple", value: "user@example.com"},
		{name: "tagged", value: "user.name+tag@example.co.uk"},
		{name: "address literal", value: "user@[192.168.1.1]"},
		{name: "display name", value: "User <user@example.com>", wantError: true},
		{name: "localhost", value: "user@localhost", wantError: true},
		{name: "double dot local", value: "user..name@example.com", wantError: true},
		{name: "leading dot local", value: ".user@example.com", wantError: true},
		{name: "bad domain label", value: "user@-example.com", wantError: true},
		{name: "numeric tld", value: "user@example.123", wantError: true},
		{name: "surrounding whitespace", value: " user@example.com", wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := Validate(test.value, IsEmail())
			if test.wantError && err == nil {
				t.Fatal("expected error")
			}
			if !test.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestIsPhoneNumber(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantError bool
	}{
		{name: "e164", value: "+14155552671"},
		{name: "formatted", value: "+1 (415) 555-2671"},
		{name: "local formatted", value: "(415) 555-2671"},
		{name: "dots", value: "415.555.2671"},
		{name: "too short", value: "123456", wantError: true},
		{name: "too long", value: "+1234567890123456", wantError: true},
		{name: "letters", value: "+1-415-CALL-NOW", wantError: true},
		{name: "plus not first", value: "1+4155552671", wantError: true},
		{name: "unmatched parenthesis", value: "+1 (415 555-2671", wantError: true},
		{name: "zero country code", value: "+04155552671", wantError: true},
		{name: "repeated digit only", value: "1111111", wantError: true},
		{name: "surrounding whitespace", value: "+14155552671 ", wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := Validate(test.value, IsPhoneNumber())
			if test.wantError && err == nil {
				t.Fatal("expected error")
			}
			if !test.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestMap_Conditions(t *testing.T) {
	transform := Map(func(payload Payload) error {
		payload.Set("enabled", true)
		return nil
	}, func(payload any) error {
		p, ok := payload.(Payload)
		if !ok {
			return errors.New("expected payload")
		}
		if value, _ := p.Get("env"); value != "prod" {
			return errors.New("expected prod env")
		}
		return nil
	})

	got, err := Apply(map[string]any{"env": "prod"}, transform)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	payload := got.(Payload)
	if value, _ := payload.Get("enabled"); value != true {
		t.Fatalf("expected mapper to run, got %v", payload)
	}
}

func TestMap_ReturnsConditionError(t *testing.T) {
	expected := errors.New("condition failed")
	transform := Map(func(payload Payload) error {
		payload.Set("enabled", true)
		return nil
	}, func(any) error {
		return expected
	})

	_, err := Apply(map[string]any{"env": "prod"}, transform)
	if !errors.Is(err, expected) {
		t.Fatalf("expected condition error, got %v", err)
	}
}

func TestRename_Conditions(t *testing.T) {
	transform := Rename("name", "service", IsString())

	got, err := Apply(map[string]any{"env": "prod", "name": "api"}, transform)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	payload := got.(Payload)
	if value, _ := payload.Get("service"); value != "api" {
		t.Fatalf("expected service to be renamed, got %v", payload)
	}
}

func TestSet_Conditions(t *testing.T) {
	transform := Set("email", "user@example.com", IsEmail())

	got, err := Apply(map[string]any{}, transform)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	payload := got.(Payload)
	if value, _ := payload.Get("email"); value != "user@example.com" {
		t.Fatalf("expected email to be set, got %v", payload)
	}
}

func TestSet_ReturnsConditionError(t *testing.T) {
	_, err := Apply(map[string]any{}, Set("email", "invalid", IsEmail()))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRename_ReturnsConditionError(t *testing.T) {
	_, err := Apply(map[string]any{"name": 10}, Rename("name", "service", IsString()))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDelete_Conditions(t *testing.T) {
	transform := Delete([]string{"debug"}, func(payload any) error {
		p, ok := payload.(Payload)
		if !ok {
			return errors.New("expected payload")
		}
		if value, _ := p.Get("env"); value != "prod" {
			return errors.New("expected prod env")
		}
		return nil
	})

	got, err := Apply(map[string]any{"env": "prod", "debug": true}, transform)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	payload := got.(Payload)
	if _, ok := payload.Get("debug"); ok {
		t.Fatalf("expected debug to be deleted, got %v", payload)
	}
}

func TestPayload_GetSetDeleteRename(t *testing.T) {
	payload := Payload{}

	payload.Set("name", "api").Rename("name", "service").Delete("missing")

	if payload.Has("name") {
		t.Fatalf("expected name to be renamed, got %v", payload)
	}
	if !payload.Has("service") {
		t.Fatalf("expected service to exist, got %v", payload)
	}
	if _, ok := payload.Get("name"); ok {
		t.Fatalf("expected name to be renamed, got %v", payload)
	}
	if value, ok := payload.Get("service"); !ok || value != "api" {
		t.Fatalf("expected service value, got %v", payload)
	}

	payload.Delete("service")
	if payload.Has("service") {
		t.Fatalf("expected service to be deleted, got %v", payload)
	}
	if _, ok := payload.Get("service"); ok {
		t.Fatalf("expected service to be deleted, got %v", payload)
	}
}

func TestMustInclude(t *testing.T) {
	payload := Payload{
		"name":  "api",
		"empty": nil,
	}

	if err := Validate(payload, MustInclude("name", "empty")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err := Validate(payload, MustInclude("name", "port", "host"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "port") || !strings.Contains(err.Error(), "host") {
		t.Fatalf("expected missing fields in error, got %v", err)
	}
	if strings.Contains(err.Error(), "name") {
		t.Fatalf("did not expect present field in error, got %v", err)
	}
}

func TestMustInclude_RequiresPayload(t *testing.T) {
	err := Validate("not payload", MustInclude("name"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "expected map[string]any") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMustNotInclude(t *testing.T) {
	payload := Payload{
		"name":  "api",
		"debug": true,
		"empty": nil,
	}

	if err := Validate(payload, MustNotInclude("trace", "verbose")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err := Validate(payload, MustNotInclude("debug", "trace", "empty"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "debug") || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected forbidden fields in error, got %v", err)
	}
	if strings.Contains(err.Error(), "trace") {
		t.Fatalf("did not expect absent field in error, got %v", err)
	}
}

func TestMustNotInclude_RequiresPayload(t *testing.T) {
	err := Validate("not payload", MustNotInclude("debug"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "expected map[string]any") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConvert_UnsupportedFormat(t *testing.T) {
	_, err := Convert([]byte(`{}`), Format("xml"), FormatJSON)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "unsupported input format") {
		t.Fatalf("unexpected error: %v", err)
	}
}
