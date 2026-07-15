// Package env populates Go structs from environment variables using struct
// field tags and provides convenience helpers for reading and writing
// individual environment variables.
//
// Struct tags use the key "env" to map fields to environment variable names:
//
//	type Config struct {
//	    Host string `env:"APP_HOST"`
//	    Port int    `env:"APP_PORT"`
//	}
//
// Nested structs are walked recursively. Fields tagged with "-" are skipped.
// Slices are populated from comma-separated values. Types implementing
// encoding.TextUnmarshaler are handled via their UnmarshalText method.
package env

import (
	"bufio"
	"bytes"
	"encoding"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	internalTag             = "env"
	internalTagDefaultValue = "default"
	internalTagExclude      = "-"
	internalTagRequired     = "required"
)

// Marshall encodes maps and structs into dotenv KEY=value data.
func Marshall(v any) ([]byte, error) {
	values, err := marshalValues(v)
	if err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var out strings.Builder
	for _, key := range keys {
		out.WriteString(key)
		out.WriteByte('=')
		out.WriteString(values[key])
		out.WriteByte('\n')
	}
	return []byte(out.String()), nil
}

// Unmarshal supports both Unmarshal(&cfg), which reads process environment
// variables, and Unmarshal(data, &cfg), which reads dotenv KEY=value data.
func Unmarshal(args ...any) error {
	switch len(args) {
	case 1:
		return deserializeStruct(reflect.ValueOf(args[0]), os.LookupEnv)
	case 2:
		data, ok := args[0].([]byte)
		if !ok {
			return fmt.Errorf("failed to unmarshal env: expected []byte, got %T", args[0])
		}
		values, err := parse(data)
		if err != nil {
			return err
		}
		return unmarshalParsed(values, args[1])
	default:
		return fmt.Errorf("failed to unmarshal env: expected 1 or 2 arguments, got %d", len(args))
	}
}

func deserializeValue(ref reflect.Value, value string) error {
	if ref.Kind() == reflect.Pointer {
		if ref.IsNil() {
			ref.Set(reflect.New(ref.Type().Elem()))
		}
		return deserializeValue(ref.Elem(), value)
	}

	refType := ref.Type()
	if refType == reflect.TypeFor[time.Duration]() {
		dur, err := time.ParseDuration(value)
		if err != nil {
			return err
		}
		ref.SetInt(int64(dur))
		return nil
	}

	pointer := ref
	if ref.Kind() != reflect.Ptr {
		pointer = ref.Addr()
	}

	if pointer.Type().Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		m := pointer.MethodByName("UnmarshalText")
		result := m.Call([]reflect.Value{reflect.ValueOf([]byte(value))})
		if !result[0].IsNil() {
			return result[0].Interface().(error)
		}
		return nil
	}

	var aggError error
	switch ref.Kind() {
	case reflect.String:
		ref.SetString(value)
	case reflect.Int:
		num, err := strconv.ParseInt(value, 10, 0)
		if err != nil {
			return err
		}
		ref.SetInt(num)
	case reflect.Int64:
		num, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return err
		}
		ref.SetInt(num)
	case reflect.Int8:
		num, err := strconv.ParseInt(value, 10, 8)
		if err != nil {
			return err
		}
		ref.SetInt(num)
	case reflect.Int16:
		num, err := strconv.ParseInt(value, 10, 16)
		if err != nil {
			return err
		}
		ref.SetInt(num)
	case reflect.Int32:
		num, err := strconv.ParseInt(value, 10, 32)
		if err != nil {
			return err
		}
		ref.SetInt(num)
	case reflect.Uint, reflect.Uint64:
		num, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return err
		}
		ref.SetUint(num)
	case reflect.Uint8:
		num, err := strconv.ParseUint(value, 10, 8)
		if err != nil {
			return err
		}
		ref.SetUint(num)
	case reflect.Uint16:
		num, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return err
		}
		ref.SetUint(num)
	case reflect.Uint32:
		num, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return err
		}
		ref.SetUint(num)
	case reflect.Bool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return err
		}
		ref.SetBool(b)
	case reflect.Float64:
		num, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return err
		}
		ref.SetFloat(num)
	case reflect.Float32:
		num, err := strconv.ParseFloat(value, 32)
		if err != nil {
			return err
		}
		ref.SetFloat(num)
	case reflect.Slice:
		elemType := refType.Elem()

		if elemType.Kind() == reflect.Slice || elemType.Kind() == reflect.Array {
			ref.SetZero()
			return fmt.Errorf("unsupported type: dimensional array")
		}
		if value == "" {
			ref.Set(reflect.MakeSlice(ref.Type(), 0, 0))
			return nil
		}

		values := strings.Split(value, ",")

		slice := reflect.MakeSlice(ref.Type(), len(values), len(values))

		for index, item := range values {
			err := deserializeValue(slice.Index(index), item)
			if err != nil {
				aggError = errors.Join(aggError, err)
			}
		}
		ref.Set(slice)
	default:
		ref.SetZero()
	}
	return aggError
}

func deserializeStruct(ref reflect.Value, lookup func(string) (string, bool)) (err error) {
	if !ref.IsValid() {
		return fmt.Errorf("failed to deserialize struct: provided invalid value")
	}
	if ref.Kind() != reflect.Pointer || ref.IsNil() {
		return fmt.Errorf("failed to deserialize struct: target must be non-nil pointer to struct")
	}
	ref = ref.Elem()
	if ref.Kind() != reflect.Struct {
		return fmt.Errorf("failed to deserialize struct: provided %s", ref.Kind())
	}

	var missingRequired []string
	refType := ref.Type()
	for index := 0; index < ref.NumField(); index++ {
		field := refType.Field(index)

		tag := field.Tag.Get(internalTag)

		if tag == internalTagExclude {
			continue
		}

		fieldRef := ref.Field(index)

		if !fieldRef.CanSet() {
			continue
		}

		isTextUnmarshaler := fieldRef.Addr().Type().Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
		if fieldRef.Kind() == reflect.Struct && !isTextUnmarshaler {
			err = errors.Join(err, deserializeStruct(fieldRef.Addr(), lookup))
		} else if fieldRef.Kind() == reflect.Pointer && fieldRef.Type().Elem().Kind() == reflect.Struct && !fieldRef.Type().Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
			fieldRef.Set(reflect.New(fieldRef.Type().Elem()))
			err = errors.Join(err, deserializeStruct(fieldRef, lookup))
		} else {
			value, exists := lookup(tag)
			defaultValue := field.Tag.Get(internalTagDefaultValue)
			required := isRequired(field)

			if required && tag != "" && (!exists || value == "") {
				missingRequired = append(missingRequired, tag)
			}

			if defaultValue != "" && (!exists || value == "") {
				err = errors.Join(err, deserializeValue(fieldRef, defaultValue))
			} else if exists {
				err = errors.Join(err, deserializeValue(fieldRef, value))
			}

		}
	}
	if len(missingRequired) > 0 {
		err = errors.Join(err, fmt.Errorf("missing required env properties: %s", strings.Join(missingRequired, ", ")))
	}
	return
}

func isRequired(field reflect.StructField) bool {
	required, err := strconv.ParseBool(field.Tag.Get(internalTagRequired))
	return err == nil && required
}

func unmarshalParsed(values map[string]string, v any) error {
	ref := reflect.ValueOf(v)
	if ref.Kind() != reflect.Pointer || ref.IsNil() {
		return fmt.Errorf("failed to unmarshal env: target must be non-nil pointer")
	}

	elem := ref.Elem()
	switch elem.Kind() {
	case reflect.Interface:
		payload := make(map[string]any, len(values))
		for key, value := range values {
			payload[key] = value
		}
		elem.Set(reflect.ValueOf(payload))
		return nil
	case reflect.Map:
		return unmarshalMap(elem, values)
	default:
		return deserializeStruct(ref, func(key string) (string, bool) {
			value, ok := values[key]
			return value, ok
		})
	}
}

func unmarshalMap(ref reflect.Value, values map[string]string) error {
	if ref.Type().Key().Kind() != reflect.String {
		return fmt.Errorf("failed to unmarshal env: map key must be string")
	}
	if ref.IsNil() {
		ref.Set(reflect.MakeMap(ref.Type()))
	}

	elemType := ref.Type().Elem()
	for key, value := range values {
		mapValue := reflect.New(elemType).Elem()
		if elemType.Kind() == reflect.Interface {
			mapValue.Set(reflect.ValueOf(value))
		} else if err := deserializeValue(mapValue, value); err != nil {
			return err
		}
		ref.SetMapIndex(reflect.ValueOf(key), mapValue)
	}
	return nil
}

func parse(data []byte) (map[string]string, error) {
	values := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		separator := strings.Index(line, "=")
		if separator == -1 {
			continue
		}

		key := strings.TrimSpace(line[:separator])
		value := strings.TrimSpace(line[separator+1:])
		if key == "" {
			continue
		}
		values[key] = unquote(value)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func unquote(value string) string {
	if len(value) < 2 {
		return value
	}
	if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
		unquoted, err := strconv.Unquote(value)
		if err == nil {
			return unquoted
		}
		return value[1 : len(value)-1]
	}
	return value
}

func marshalValues(v any) (map[string]string, error) {
	if v == nil {
		return map[string]string{}, nil
	}
	return marshalReflectValue(reflect.ValueOf(v))
}

func marshalReflectValue(ref reflect.Value) (map[string]string, error) {
	for ref.Kind() == reflect.Pointer || ref.Kind() == reflect.Interface {
		if ref.IsNil() {
			return map[string]string{}, nil
		}
		ref = ref.Elem()
	}

	switch ref.Kind() {
	case reflect.Map:
		if ref.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("failed to marshal env: map key must be string")
		}
		values := make(map[string]string, ref.Len())
		iter := ref.MapRange()
		for iter.Next() {
			values[iter.Key().String()] = encodeValue(iter.Value())
		}
		return values, nil
	case reflect.Struct:
		values := map[string]string{}
		return values, marshalStruct(ref, values)
	default:
		return nil, fmt.Errorf("failed to marshal env: unsupported type %s", ref.Kind())
	}
}

func marshalStruct(ref reflect.Value, values map[string]string) error {
	refType := ref.Type()
	for index := 0; index < ref.NumField(); index++ {
		field := refType.Field(index)
		tag := field.Tag.Get(internalTag)
		if tag == internalTagExclude {
			continue
		}

		fieldRef := ref.Field(index)
		if !fieldRef.CanInterface() {
			continue
		}

		for fieldRef.Kind() == reflect.Pointer {
			if fieldRef.IsNil() {
				break
			}
			fieldRef = fieldRef.Elem()
		}

		isTextMarshaler := fieldRef.CanInterface() && reflect.TypeOf(fieldRef.Interface()).Implements(reflect.TypeFor[encoding.TextMarshaler]())
		if tag == "" && fieldRef.Kind() == reflect.Struct && !isTextMarshaler && fieldRef.Type() != reflect.TypeFor[time.Duration]() {
			if err := marshalStruct(fieldRef, values); err != nil {
				return err
			}
			continue
		}
		if tag == "" {
			continue
		}
		values[tag] = encodeValue(fieldRef)
	}
	return nil
}

func encodeValue(ref reflect.Value) string {
	for ref.Kind() == reflect.Pointer || ref.Kind() == reflect.Interface {
		if ref.IsNil() {
			return ""
		}
		ref = ref.Elem()
	}

	if ref.CanInterface() {
		if marshaler, ok := ref.Interface().(encoding.TextMarshaler); ok {
			data, err := marshaler.MarshalText()
			if err == nil {
				return string(data)
			}
		}
	}

	switch ref.Kind() {
	case reflect.Slice, reflect.Array:
		items := make([]string, 0, ref.Len())
		for index := 0; index < ref.Len(); index++ {
			items = append(items, encodeValue(ref.Index(index)))
		}
		return strings.Join(items, ",")
	default:
		return fmt.Sprint(ref.Interface())
	}
}
