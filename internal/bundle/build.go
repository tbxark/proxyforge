package bundle

// Built is what Build did: the keys it used and the files it packed.
type Built struct {
	Key Key
	// KeyCreated says key.json did not exist and was made, with new random tokens.
	KeyCreated bool
	// Missing lists the top-level folders that have no SPECIFIC_TOKEN, so only AUTH_TOKEN protects them.
	Missing []string
	// Files are the packed files, as slash-separated paths relative to the folder.
	Files []string
	// Text is the encrypted bundle content written to out.
	Text string
}

// Build encrypts the folder in into the text file out, with the keys of keyPath (created from the folder when missing).
func Build(in, keyPath, out string) (*Built, error) {
	key, created, err := LoadOrCreateKey(keyPath, in)
	if err != nil {
		return nil, err
	}
	missing, err := MissingTokens(key, in)
	if err != nil {
		return nil, err
	}
	text, files, err := Pack(in, key)
	if err != nil {
		return nil, err
	}
	if err := WriteText(out, text); err != nil {
		return nil, err
	}
	return &Built{Key: key, KeyCreated: created, Missing: missing, Files: files, Text: text}, nil
}
