package breeze

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	masterKeyFile    = ".breeze.key"
	masterKeyEnv     = "BREEZE_MASTER_KEY"
	encryptedValueV1 = "enc:v1:"
	aes256KeySize    = 32
)

func Keygen() error {
	return KeygenAt(".")
}

func KeygenAt(root string) error {
	keyPath := filepath.Join(root, masterKeyFile)
	if _, exists := os.LookupEnv(masterKeyEnv); exists {
		if _, err := loadMasterKeyAt(root); err != nil {
			return err
		}
		return ensureKeyIgnoredAt(root)
	}

	if _, err := os.Stat(keyPath); err == nil {
		if err := ensureKeyIgnoredAt(root); err != nil {
			return err
		}
		return fmt.Errorf("%s already exists", keyPath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking %s: %w", keyPath, err)
	}

	key := make([]byte, aes256KeySize)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("generating master key: %w", err)
	}
	if err := ensureKeyIgnoredAt(root); err != nil {
		return err
	}
	if err := writeMasterKeyAt(root, key); err != nil {
		return err
	}
	return nil
}

func Encrypt() (int, error) {
	return transformSecrets(true)
}

func Decrypt() (int, error) {
	return transformSecrets(false)
}

func transformSecrets(encrypt bool) (int, error) {
	values, declarations, err := loadConfigAndSchema(".breeze", ".breeze.schema")
	if err != nil {
		return 0, err
	}
	if err := validateValues(values, declarations); err != nil {
		return 0, fmt.Errorf("validating .breeze: %w", err)
	}
	return transformSecretFiles([]string{".breeze"}, ".", declarations, encrypt)
}

func transformSecretFiles(configPaths []string, root string, declarations map[string]declaration, encrypt bool) (int, error) {
	type transformation struct {
		path    string
		values  map[string]string
		changed int
	}
	var transformations []transformation
	for index, path := range configPaths {
		values, err := readConfigValues(path)
		if err != nil {
			if index > 0 && os.IsNotExist(err) {
				continue
			}
			return 0, err
		}
		changed, err := transformSecretValues(values, declarations, root, encrypt)
		if err != nil {
			return 0, err
		}
		if changed == 0 {
			continue
		}
		transformations = append(transformations, transformation{path: path, values: values, changed: changed})
	}

	totalChanged := 0
	for _, transformation := range transformations {
		if err := writeConfig(transformation.path, transformation.values); err != nil {
			return 0, err
		}
		totalChanged += transformation.changed
	}
	return totalChanged, nil
}

func readConfigValues(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	values, err := Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return values, nil
}

func transformSecretValues(values map[string]string, declarations map[string]declaration, root string, encrypt bool) (int, error) {
	if !encrypt {
		return decryptSecretValuesAt(values, declarations, root)
	}

	var key []byte
	keyLoaded := false
	getKey := func() ([]byte, error) {
		if !keyLoaded {
			var err error
			key, err = loadMasterKeyAt(root)
			if err != nil {
				return nil, err
			}
			keyLoaded = true
		}
		return key, nil
	}

	keyNames := make([]string, 0, len(values))
	for name := range values {
		keyNames = append(keyNames, name)
	}
	sort.Strings(keyNames)

	changed := 0
	for _, name := range keyNames {
		if declarations[name].value.name != "secret" {
			continue
		}
		value := values[name]
		if strings.HasPrefix(value, encryptedValueV1) {
			masterKey, err := getKey()
			if err != nil {
				return 0, err
			}
			if _, err := decryptValue(masterKey, name, value); err != nil {
				return 0, fmt.Errorf("%s: existing encrypted value is invalid: %w", name, err)
			}
			continue
		}
		if strings.HasPrefix(value, "enc:") {
			return 0, fmt.Errorf("%s: unsupported encrypted value version", name)
		}
		if value == "" {
			continue
		}
		if err := validateValue(value, declarations[name].value); err != nil {
			return 0, fmt.Errorf("%s: %w", name, err)
		}
		masterKey, err := getKey()
		if err != nil {
			return 0, err
		}
		encrypted, err := encryptValue(masterKey, name, value)
		if err != nil {
			return 0, fmt.Errorf("encrypting %s: %w", name, err)
		}
		values[name] = encrypted
		changed++
	}
	return changed, nil
}

func decryptSecretValues(values map[string]string, declarations map[string]declaration) (int, error) {
	return decryptSecretValuesAt(values, declarations, ".")
}

func decryptSecretValuesAt(values map[string]string, declarations map[string]declaration, root string) (int, error) {
	var key []byte
	keyLoaded := false
	getKey := func() ([]byte, error) {
		if !keyLoaded {
			var err error
			key, err = loadMasterKeyAt(root)
			if err != nil {
				return nil, err
			}
			keyLoaded = true
		}
		return key, nil
	}

	keys := make([]string, 0, len(values))
	for name := range values {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	changed := 0
	for _, name := range keys {
		if declarations[name].value.name != "secret" {
			continue
		}
		value := values[name]
		if !strings.HasPrefix(value, encryptedValueV1) {
			if strings.HasPrefix(value, "enc:") {
				return 0, fmt.Errorf("%s: unsupported encrypted value version", name)
			}
			continue
		}
		masterKey, err := getKey()
		if err != nil {
			return 0, err
		}
		plaintext, err := decryptValue(masterKey, name, value)
		if err != nil {
			return 0, fmt.Errorf("decrypting %s: %w", name, err)
		}
		if err := validateValue(plaintext, declarations[name].value); err != nil {
			return 0, fmt.Errorf("decrypted %s: %w", name, err)
		}
		values[name] = plaintext
		changed++
	}
	return changed, nil
}

func loadMasterKey() ([]byte, error) {
	return loadMasterKeyAt(".")
}

func loadMasterKeyAt(root string) ([]byte, error) {
	if value, exists := os.LookupEnv(masterKeyEnv); exists {
		key, err := parseEnvironmentKey(value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", masterKeyEnv, err)
		}
		return key, nil
	}

	keyPath := filepath.Join(root, masterKeyFile)
	key, err := os.ReadFile(keyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("master key not found; run breeze keygen or set %s", masterKeyEnv)
		}
		return nil, fmt.Errorf("reading %s: %w", keyPath, err)
	}
	if len(key) != aes256KeySize {
		return nil, fmt.Errorf("%s must contain exactly %d bytes", keyPath, aes256KeySize)
	}
	return key, nil
}

func parseEnvironmentKey(value string) ([]byte, error) {
	trimmed := strings.TrimSpace(value)
	if decoded, err := hex.DecodeString(trimmed); err == nil && len(decoded) == aes256KeySize {
		return decoded, nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(decoded) == aes256KeySize {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil && len(decoded) == aes256KeySize {
		return decoded, nil
	}
	if len(value) == aes256KeySize {
		return []byte(value), nil
	}
	return nil, fmt.Errorf("must be 32 raw bytes, 64 hexadecimal characters, or base64-encoded 32 bytes")
}

func encryptValue(key []byte, name, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("creating AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("creating GCM cipher: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generating nonce: %w", err)
	}
	payload := gcm.Seal(nonce, nonce, []byte(plaintext), []byte("breeze:v1:"+name))
	return encryptedValueV1 + base64.RawStdEncoding.EncodeToString(payload), nil
}

func decryptValue(key []byte, name, value string) (string, error) {
	encoded := strings.TrimPrefix(value, encryptedValueV1)
	payload, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("invalid ciphertext encoding")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("creating AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("creating GCM cipher: %w", err)
	}
	if len(payload) < gcm.NonceSize()+gcm.Overhead() {
		return "", fmt.Errorf("ciphertext is too short")
	}
	nonce := payload[:gcm.NonceSize()]
	ciphertext := payload[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte("breeze:v1:"+name))
	if err != nil {
		return "", fmt.Errorf("authentication failed")
	}
	return string(plaintext), nil
}

func writeMasterKey(key []byte) error {
	return writeMasterKeyAt(".", key)
}

func writeMasterKeyAt(root string, key []byte) error {
	keyPath := filepath.Join(root, masterKeyFile)
	file, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("creating %s: %w", keyPath, err)
	}
	n, err := file.Write(key)
	if err != nil || n != len(key) {
		if err == nil {
			err = io.ErrShortWrite
		}
		closeErr := file.Close()
		removeErr := os.Remove(keyPath)
		if closeErr != nil {
			err = fmt.Errorf("%w (closing key file: %v)", err, closeErr)
		}
		if removeErr != nil {
			return fmt.Errorf("writing %s: %v; removing incomplete key: %w", keyPath, err, removeErr)
		}
		return fmt.Errorf("writing %s: %w", keyPath, err)
	}
	if err := file.Sync(); err != nil {
		closeErr := file.Close()
		removeErr := os.Remove(keyPath)
		if closeErr != nil {
			err = fmt.Errorf("%w (closing key file: %v)", err, closeErr)
		}
		if removeErr != nil {
			return fmt.Errorf("syncing %s: %v; removing incomplete key: %w", keyPath, err, removeErr)
		}
		return fmt.Errorf("syncing %s: %w", keyPath, err)
	}
	if err := file.Close(); err != nil {
		if removeErr := os.Remove(keyPath); removeErr != nil {
			return fmt.Errorf("closing %s: %v; removing incomplete key: %w", keyPath, err, removeErr)
		}
		return fmt.Errorf("closing %s: %w", keyPath, err)
	}
	return nil
}

func ensureKeyIgnored() error {
	return ensureKeyIgnoredAt(".")
}

func ensureKeyIgnoredAt(root string) error {
	if err := appendIgnoreEntry(filepath.Join(root, ".gitignore")); err != nil {
		return err
	}
	draftyPath := filepath.Join(root, ".drafty")
	info, err := os.Stat(draftyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("checking .drafty: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", draftyPath)
	}
	return appendIgnoreEntry(filepath.Join(draftyPath, ".draftignore"))
}

func appendIgnoreEntry(path string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == masterKeyFile {
			return nil
		}
	}

	var addition string
	if len(data) > 0 && data[len(data)-1] != '\n' {
		addition = "\n"
	}
	addition += masterKeyFile + "\n"
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("updating %s: %w", path, err)
	}
	if _, err := io.WriteString(file, addition); err != nil {
		closeErr := file.Close()
		if closeErr != nil {
			return fmt.Errorf("writing %s: %v; closing file: %w", path, err, closeErr)
		}
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", path, err)
	}
	return nil
}

func renderConfig(values map[string]string) []byte {
	var content bytes.Buffer
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(&content, "%s = %s\n", key, formatConfigValue(values[key]))
	}
	return content.Bytes()
}

func writeConfig(path string, values map[string]string) error {
	content := renderConfig(values)

	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("checking %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".breeze-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temporary config file: %w", err)
	}
	tempPath := temp.Name()
	n, err := temp.Write(content)
	if err != nil || n != len(content) {
		if err == nil {
			err = io.ErrShortWrite
		}
		closeErr := temp.Close()
		if closeErr != nil {
			err = fmt.Errorf("%w (closing temporary file: %v)", err, closeErr)
		}
		return cleanupConfigTemp(tempPath, fmt.Errorf("writing temporary config file: %w", err))
	}
	if err := temp.Sync(); err != nil {
		closeErr := temp.Close()
		if closeErr != nil {
			err = fmt.Errorf("%w (closing temporary file: %v)", err, closeErr)
		}
		return cleanupConfigTemp(tempPath, fmt.Errorf("syncing temporary config file: %w", err))
	}
	if err := temp.Close(); err != nil {
		return cleanupConfigTemp(tempPath, fmt.Errorf("closing temporary config file: %w", err))
	}
	if err := os.Rename(tempPath, path); err != nil {
		return cleanupConfigTemp(tempPath, fmt.Errorf("replacing %s: %w", path, err))
	}
	if err := os.Chmod(path, info.Mode().Perm()); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", path, err)
	}
	return nil
}

func cleanupConfigTemp(path string, cause error) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%w; removing temporary file: %v", cause, err)
	}
	return cause
}

func formatConfigValue(value string) string {
	needsQuotes := value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n")
	if len(value) > 0 && (value[0] == '"' || value[0] == '\'' || value[0] == '#') {
		needsQuotes = true
	}
	for i := 1; i < len(value); i++ {
		if value[i] == '#' && (value[i-1] == ' ' || value[i-1] == '\t') {
			needsQuotes = true
			break
		}
	}
	if !needsQuotes {
		return value
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
