package transformer

import (
	"fmt"
	"math/big"
	"net"
	"net/mail"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0x626f/gota/json"
)

var ethAddressExpression = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

const solanaAddressDecodedLength = 32

var base58AlphabetIndexes = func() map[rune]int64 {
	indexes := make(map[rune]int64, 58)
	for index, r := range "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz" {
		indexes[r] = int64(index)
	}
	return indexes
}()

// Regex validates that the JSON representation of a value matches a pattern.
func Regex(pattern string, name ...string) Condition {
	expression, err := regexp.Compile(pattern)
	condition := regexConditionName(pattern, name...)
	return func(value any) error {
		if err != nil {
			return conditionError(value, condition, fmt.Errorf("invalid regex %q: %w", pattern, err))
		}

		data, err := json.Marshall(value)
		if err != nil {
			return err
		}
		if !expression.Match(data) {
			return conditionError(value, condition, nil)
		}
		return nil
	}
}

// IsEmail validates that a value is an email address.
func IsEmail() Condition {
	return func(value any) error {
		stringValue, err := requireString(value)
		if err != nil {
			return conditionError(value, "email", err)
		}
		if err := validateEmail(stringValue); err != nil {
			return conditionError(value, "email", err)
		}
		return nil
	}
}

// IsEthAddress validates that a value is an Ethereum address.
func IsEthAddress() Condition {
	return matchString("ethereum address", ethAddressExpression)
}

// IsSolanaAddress validates that a value is a Solana public key address.
func IsSolanaAddress() Condition {
	return func(value any) error {
		stringValue, err := requireString(value)
		if err != nil {
			return conditionError(value, "Solana address", err)
		}
		if err := validateSolanaAddress(stringValue); err != nil {
			return conditionError(value, "Solana address", err)
		}
		return nil
	}
}

// IsPhoneNumber validates that a value is a phone number.
func IsPhoneNumber() Condition {
	return func(value any) error {
		stringValue, err := requireString(value)
		if err != nil {
			return conditionError(value, "phone number", err)
		}
		if err := validatePhoneNumber(stringValue); err != nil {
			return conditionError(value, "phone number", err)
		}
		return nil
	}
}

// IsString validates that a value is a string.
func IsString() Condition {
	return func(value any) error {
		valueType := reflect.TypeOf(value)
		if valueType == nil || valueType.Kind() != reflect.String {
			return conditionError(value, "string", nil)
		}
		return nil
	}
}

// IsNumber validates that a value is numeric.
func IsNumber() Condition {
	return func(value any) error {
		valueType := reflect.TypeOf(value)
		if valueType == nil {
			return conditionError(value, "number", nil)
		}

		switch valueType.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64:
			return nil
		default:
			return conditionError(value, "number", nil)
		}
	}
}

// IsIPv4 validates that a value is an IPv4 address.
func IsIPv4() Condition {
	return func(value any) error {
		stringValue, err := requireString(value)
		if err != nil {
			return conditionError(value, "IPv4", err)
		}
		if ip := net.ParseIP(stringValue); ip == nil || ip.To4() == nil {
			return conditionError(value, "IPv4", nil)
		}
		return nil
	}
}

// IsIPv6 validates that a value is an IPv6 address.
func IsIPv6() Condition {
	return func(value any) error {
		stringValue, err := requireString(value)
		if err != nil {
			return conditionError(value, "IPv6", err)
		}
		if ip := net.ParseIP(stringValue); ip == nil || ip.To4() != nil {
			return conditionError(value, "IPv6", nil)
		}
		return nil
	}
}

func validateEmail(value string) error {
	email := strings.TrimSpace(value)
	if email == "" {
		return fmt.Errorf("empty value")
	}
	if email != value {
		return fmt.Errorf("contains surrounding whitespace")
	}
	if len(email) > 254 {
		return fmt.Errorf("exceeds 254 characters")
	}

	address, err := mail.ParseAddress(email)
	if err != nil {
		return err
	}
	if address.Name != "" || address.Address != email {
		return fmt.Errorf("display names are not supported")
	}

	parts := strings.Split(address.Address, "@")
	if len(parts) != 2 {
		return fmt.Errorf("must contain one @")
	}

	local := parts[0]
	domain := parts[1]
	if err := validateEmailLocal(local); err != nil {
		return fmt.Errorf("invalid local part: %w", err)
	}
	if err := validateEmailDomain(domain); err != nil {
		return fmt.Errorf("invalid domain: %w", err)
	}
	return nil
}

func validateEmailLocal(local string) error {
	if local == "" {
		return fmt.Errorf("empty")
	}
	if len(local) > 64 {
		return fmt.Errorf("exceeds 64 characters")
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") {
		return fmt.Errorf("dot cannot be first or last")
	}
	if strings.Contains(local, "..") {
		return fmt.Errorf("consecutive dots are not allowed")
	}
	for _, r := range local {
		if !isEmailLocalRune(r) {
			return fmt.Errorf("contains invalid character %q", r)
		}
	}
	return nil
}

func isEmailLocalRune(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	switch r {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '/', '=', '?', '^', '_', '`', '{', '|', '}', '~', '.':
		return true
	default:
		return false
	}
}

func validateEmailDomain(domain string) error {
	if domain == "" {
		return fmt.Errorf("empty")
	}
	if len(domain) > 253 {
		return fmt.Errorf("exceeds 253 characters")
	}
	if strings.HasPrefix(domain, "[") && strings.HasSuffix(domain, "]") {
		ip := net.ParseIP(strings.TrimSuffix(strings.TrimPrefix(domain, "["), "]"))
		if ip == nil {
			return fmt.Errorf("invalid address literal")
		}
		return nil
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return fmt.Errorf("dot cannot be first or last")
	}
	if strings.Contains(domain, "..") {
		return fmt.Errorf("consecutive dots are not allowed")
	}

	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return fmt.Errorf("must contain a top-level domain")
	}
	for _, label := range labels {
		if err := validateDomainLabel(label); err != nil {
			return err
		}
	}

	tld := labels[len(labels)-1]
	if utf8.RuneCountInString(tld) < 2 {
		return fmt.Errorf("top-level domain is too short")
	}
	for _, r := range tld {
		if !unicode.IsLetter(r) {
			return fmt.Errorf("top-level domain must contain only letters")
		}
	}
	return nil
}

func validateDomainLabel(label string) error {
	if label == "" {
		return fmt.Errorf("empty domain label")
	}
	if len(label) > 63 {
		return fmt.Errorf("domain label exceeds 63 characters")
	}
	if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return fmt.Errorf("domain label cannot start or end with hyphen")
	}
	for _, r := range label {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
			return fmt.Errorf("domain label contains invalid character %q", r)
		}
	}
	return nil
}

func validatePhoneNumber(value string) error {
	phone := strings.TrimSpace(value)
	if phone == "" {
		return fmt.Errorf("empty value")
	}
	if phone != value {
		return fmt.Errorf("contains surrounding whitespace")
	}

	digits := strings.Builder{}
	hasPlus := false
	openParentheses := 0

	for i, r := range phone {
		switch {
		case unicode.IsDigit(r):
			digits.WriteRune(r)
		case r == '+':
			if i != 0 {
				return fmt.Errorf("plus sign must be first")
			}
			hasPlus = true
		case r == ' ' || r == '-' || r == '.':
			continue
		case r == '(':
			openParentheses++
			if openParentheses > 1 {
				return fmt.Errorf("nested parentheses are not allowed")
			}
		case r == ')':
			if openParentheses == 0 {
				return fmt.Errorf("unmatched closing parenthesis")
			}
			openParentheses--
		default:
			return fmt.Errorf("contains invalid character %q", r)
		}
	}

	if openParentheses != 0 {
		return fmt.Errorf("unclosed parenthesis")
	}

	number := digits.String()
	if len(number) < 7 {
		return fmt.Errorf("must contain at least 7 digits")
	}
	if len(number) > 15 {
		return fmt.Errorf("must contain at most 15 digits")
	}
	if hasPlus && number[0] == '0' {
		return fmt.Errorf("country code cannot start with zero")
	}
	if allRunesEqual(number) {
		return fmt.Errorf("cannot contain the same digit only")
	}
	return nil
}

func validateSolanaAddress(value string) error {
	if value == "" {
		return fmt.Errorf("empty value")
	}
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("contains surrounding whitespace")
	}

	decoded, err := decodeBase58(value)
	if err != nil {
		return err
	}
	if len(decoded) != solanaAddressDecodedLength {
		return fmt.Errorf("must decode to %d bytes", solanaAddressDecodedLength)
	}
	return nil
}

func decodeBase58(value string) ([]byte, error) {
	result := big.NewInt(0)
	base := big.NewInt(58)

	for _, r := range value {
		digit, ok := base58AlphabetIndexes[r]
		if !ok {
			return nil, fmt.Errorf("contains invalid base58 character %q", r)
		}
		result.Mul(result, base)
		result.Add(result, big.NewInt(digit))
	}

	decoded := result.Bytes()
	leadingZeros := 0
	for _, r := range value {
		if r != '1' {
			break
		}
		leadingZeros++
	}

	if leadingZeros == 0 {
		return decoded, nil
	}
	return append(make([]byte, leadingZeros), decoded...), nil
}

func allRunesEqual(value string) bool {
	if value == "" {
		return false
	}
	first := rune(value[0])
	for _, r := range value[1:] {
		if r != first {
			return false
		}
	}
	return true
}

func matchString(name string, expression *regexp.Regexp) Condition {
	return func(value any) error {
		stringValue, err := requireString(value)
		if err != nil {
			return conditionError(value, name, err)
		}
		if !expression.MatchString(stringValue) {
			return conditionError(value, name, nil)
		}
		return nil
	}
}

func requireString(value any) (string, error) {
	stringValue, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("must be string")
	}
	return stringValue, nil
}

func regexConditionName(pattern string, name ...string) string {
	if len(name) > 0 && strings.TrimSpace(name[0]) != "" {
		return strings.TrimSpace(name[0])
	}
	return fmt.Sprintf("regex %q", pattern)
}

func conditionError(value any, condition string, cause error) error {
	if cause != nil {
		return fmt.Errorf("value %v violates %s condition: %w", value, condition, cause)
	}
	return fmt.Errorf("value %v violates %s condition", value, condition)
}

// MustInclude validates that a payload includes all required keys.
func MustInclude(keys ...string) Condition {
	return func(value any) error {
		payload, ok := toPayload(value)
		if !ok {
			return fmt.Errorf("expected map[string]any, got %T", value)
		}

		missing := make([]string, 0, len(keys))
		for _, key := range keys {
			if !payload.Has(key) {
				missing = append(missing, key)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		return fmt.Errorf("payload missing required fields: %s", strings.Join(missing, ", "))
	}
}

// MustNotInclude validates that a payload excludes all forbidden keys.
func MustNotInclude(keys ...string) Condition {
	return func(value any) error {
		payload, ok := toPayload(value)
		if !ok {
			return fmt.Errorf("expected map[string]any, got %T", value)
		}

		included := make([]string, 0, len(keys))
		for _, key := range keys {
			if payload.Has(key) {
				included = append(included, key)
			}
		}
		if len(included) == 0 {
			return nil
		}
		return fmt.Errorf("payload includes forbidden fields: %s", strings.Join(included, ", "))
	}
}
