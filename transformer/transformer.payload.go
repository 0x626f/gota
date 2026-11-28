package transformer

// Get returns the value stored for key.
func (payload Payload) Get(key string) (any, bool) {
	value, ok := payload[key]
	return value, ok
}

// Has reports whether key exists in payload.
func (payload Payload) Has(key string) bool {
	_, ok := payload[key]
	return ok
}

// Set stores value for key and returns payload for chaining.
func (payload Payload) Set(key string, value any) Payload {
	payload[key] = value
	return payload
}

// Delete removes keys from payload and returns payload for chaining.
func (payload Payload) Delete(keys ...string) Payload {
	for _, key := range keys {
		delete(payload, key)
	}
	return payload
}

// Rename renames a key when it exists and returns payload for chaining.
func (payload Payload) Rename(from string, to string) Payload {
	value, ok := payload.Get(from)
	if !ok {
		return payload
	}
	payload.Delete(from)
	payload.Set(to, value)
	return payload
}
