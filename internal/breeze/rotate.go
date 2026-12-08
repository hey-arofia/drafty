package breeze

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type configUpdate struct {
	path     string
	original []byte
	updated  []byte
	mode     os.FileMode
}

type rotationPending struct {
	update configUpdate
	temp   string
}

func runRotateKey(workspace workspaceContext) int {
	if _, exists := os.LookupEnv(masterKeyEnv); exists {
		return commandFailure("rotate-key", fmt.Errorf("unset %s before rotating %s", masterKeyEnv, masterKeyFile))
	}

	oldKey, err := loadMasterKeyAt(workspace.root)
	if err != nil {
		return commandFailure("rotate-key", err)
	}
	newKey := make([]byte, aes256KeySize)
	if _, err := rand.Read(newKey); err != nil {
		return commandFailure("rotate-key", fmt.Errorf("generating master key: %w", err))
	}

	configPaths, err := findConfigFiles(workspace.root)
	if err != nil {
		return commandFailure("rotate-key", err)
	}
	updates := make([]configUpdate, 0, len(configPaths))
	total := 0
	for _, path := range configPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			return commandFailure("rotate-key", fmt.Errorf("reading %s: %w", path, err))
		}
		info, err := os.Lstat(path)
		if err != nil {
			return commandFailure("rotate-key", fmt.Errorf("checking %s: %w", path, err))
		}
		if !info.Mode().IsRegular() {
			return commandFailure("rotate-key", fmt.Errorf("%s is not a regular file", path))
		}
		values, err := Parse(bytes.NewReader(data))
		if err != nil {
			return commandFailure("rotate-key", fmt.Errorf("parsing %s: %w", path, err))
		}
		changed, err := rotateSecretValues(values, oldKey, newKey)
		if err != nil {
			return commandFailure("rotate-key", fmt.Errorf("%s: %w", path, err))
		}
		if changed == 0 {
			continue
		}
		updates = append(updates, configUpdate{
			path:     path,
			original: data,
			updated:  renderConfig(values),
			mode:     info.Mode().Perm(),
		})
		total += changed
	}

	if err := ensureKeyIgnoredAt(workspace.root); err != nil {
		return commandFailure("rotate-key", err)
	}
	if err := commitKeyRotation(workspace.root, oldKey, newKey, updates); err != nil {
		return commandFailure("rotate-key", err)
	}
	if total == 0 {
		fmt.Println("Generated a new .breeze.key; no encrypted values were present.")
	} else {
		fmt.Printf("Rotated %d secret value(s) across %d file(s).\n", total, len(updates))
	}
	return 0
}

func rotateSecretValues(values map[string]string, oldKey, newKey []byte) (int, error) {
	changed := 0
	for _, key := range sortedKeys(values) {
		value := values[key]
		if !strings.HasPrefix(value, encryptedValueV1) {
			if strings.HasPrefix(value, "enc:") {
				return 0, fmt.Errorf("%s: unsupported encrypted value version", key)
			}
			continue
		}
		plaintext, err := decryptValue(oldKey, key, value)
		if err != nil {
			return 0, fmt.Errorf("decrypting %s: %w", key, err)
		}
		encrypted, err := encryptValue(newKey, key, plaintext)
		if err != nil {
			return 0, fmt.Errorf("encrypting %s: %w", key, err)
		}
		values[key] = encrypted
		changed++
	}
	return changed, nil
}

func commitKeyRotation(root string, oldKey, newKey []byte, updates []configUpdate) error {
	pending := make([]rotationPending, 0, len(updates))
	for _, update := range updates {
		temp, err := writeTempFile(filepath.Dir(update.path), update.updated, update.mode)
		if err != nil {
			cleanupRotationTemps(pending)
			return fmt.Errorf("preparing %s: %w", update.path, err)
		}
		pending = append(pending, rotationPending{update: update, temp: temp})
	}

	keyPath := filepath.Join(root, masterKeyFile)
	keyTemp, err := writeTempFile(root, newKey, 0o600)
	if err != nil {
		cleanupRotationTemps(pending)
		return err
	}
	if err := os.Rename(keyTemp, keyPath); err != nil {
		os.Remove(keyTemp)
		cleanupRotationTemps(pending)
		return fmt.Errorf("replacing %s: %w", keyPath, err)
	}

	for index, file := range pending {
		if err := os.Rename(file.temp, file.update.path); err != nil {
			restoreMasterKey(keyPath, oldKey)
			for restoreIndex := 0; restoreIndex < index; restoreIndex++ {
				restoreConfigFile(pending[restoreIndex].update)
			}
			for cleanupIndex := index; cleanupIndex < len(pending); cleanupIndex++ {
				os.Remove(pending[cleanupIndex].temp)
			}
			return fmt.Errorf("replacing %s: %w", file.update.path, err)
		}
	}
	return nil
}

func writeTempFile(dir string, data []byte, mode os.FileMode) (string, error) {
	temp, err := os.CreateTemp(dir, ".breeze-rotate-*.tmp")
	if err != nil {
		return "", fmt.Errorf("creating temporary file: %w", err)
	}
	tempPath := temp.Name()
	success := false
	defer func() {
		if !success {
			temp.Close()
			os.Remove(tempPath)
		}
	}()

	written, err := temp.Write(data)
	if err != nil || written != len(data) {
		if err == nil {
			err = io.ErrShortWrite
		}
		return "", fmt.Errorf("writing temporary file: %w", err)
	}
	if err := temp.Chmod(mode); err != nil {
		return "", fmt.Errorf("setting temporary file permissions: %w", err)
	}
	if err := temp.Sync(); err != nil {
		return "", fmt.Errorf("syncing temporary file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return "", fmt.Errorf("closing temporary file: %w", err)
	}
	success = true
	return tempPath, nil
}

func cleanupRotationTemps(pending []rotationPending) {
	for _, file := range pending {
		os.Remove(file.temp)
	}
}

func restoreMasterKey(path string, key []byte) {
	temp, err := writeTempFile(filepath.Dir(path), key, 0o600)
	if err != nil {
		return
	}
	if err := os.Rename(temp, path); err != nil {
		os.Remove(temp)
	}
}

func restoreConfigFile(update configUpdate) {
	temp, err := writeTempFile(filepath.Dir(update.path), update.original, update.mode)
	if err != nil {
		return
	}
	if err := os.Rename(temp, update.path); err != nil {
		os.Remove(temp)
	}
}
