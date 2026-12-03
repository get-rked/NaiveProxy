package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

var encryptedArchiveMagic = []byte{'N', 'P', 'B', 'K', 1}

const encryptedChunkSize = 64 * 1024

func LoadEncryptionKey(path string) ([]byte, error) {
	if path == "" {
		path = os.Getenv("NAIVEPROXY_BACKUP_KEY_FILE")
	}
	if path == "" {
		path = "/etc/naiveproxy/backup.key"
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("backup encryption key must be a regular file")
	}
	if info.Mode().Perm()&0007 != 0 {
		return nil, fmt.Errorf("backup encryption key must not be accessible by other users")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	encoded := strings.TrimSpace(string(raw))
	if len(encoded) == 64 {
		key, err := hex.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("invalid backup encryption key: %w", err)
		}
		return key, nil
	}
	if len(raw) == 32 {
		return append([]byte(nil), raw...), nil
	}
	return nil, fmt.Errorf("backup encryption key must be 32 raw bytes or 64 hexadecimal characters")
}

func encryptArchive(dst io.Writer, src io.Reader, key []byte) error {
	if len(key) != 32 {
		return fmt.Errorf("backup encryption key must contain 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	var prefix [8]byte
	if _, err := rand.Read(prefix[:]); err != nil {
		return err
	}
	if _, err := dst.Write(encryptedArchiveMagic); err != nil {
		return err
	}
	if _, err := dst.Write(prefix[:]); err != nil {
		return err
	}
	buf := make([]byte, encryptedChunkSize)
	var counter uint32
	for {
		n, readErr := io.ReadFull(src, buf)
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			return readErr
		}
		if n > 0 {
			if counter == ^uint32(0) {
				return fmt.Errorf("backup contains too many encrypted chunks")
			}
			nonce := make([]byte, aead.NonceSize())
			copy(nonce, prefix[:])
			binary.BigEndian.PutUint32(nonce[8:], counter)
			aad := make([]byte, 8)
			binary.BigEndian.PutUint32(aad[:4], counter)
			binary.BigEndian.PutUint32(aad[4:], uint32(n))
			sealed := aead.Seal(nil, nonce, buf[:n], aad)
			if err := binary.Write(dst, binary.BigEndian, uint32(n)); err != nil {
				return err
			}
			if _, err := dst.Write(sealed); err != nil {
				return err
			}
			counter++
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			break
		}
	}
	return binary.Write(dst, binary.BigEndian, uint32(0))
}

func decryptArchive(dst io.Writer, src io.Reader, key []byte) error {
	if len(key) != 32 {
		return fmt.Errorf("backup encryption key must contain 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	magic := make([]byte, len(encryptedArchiveMagic))
	if _, err := io.ReadFull(src, magic); err != nil {
		return fmt.Errorf("truncated encrypted backup header: %w", err)
	}
	for i := range encryptedArchiveMagic {
		if magic[i] != encryptedArchiveMagic[i] {
			return fmt.Errorf("invalid encrypted backup header")
		}
	}
	var prefix [8]byte
	if _, err := io.ReadFull(src, prefix[:]); err != nil {
		return fmt.Errorf("truncated encrypted backup nonce: %w", err)
	}
	var counter uint32
	for {
		var size uint32
		if err := binary.Read(src, binary.BigEndian, &size); err != nil {
			return fmt.Errorf("encrypted backup is missing its end marker: %w", err)
		}
		if size == 0 {
			var trailing [1]byte
			n, err := io.ReadFull(src, trailing[:])
			if n != 0 || err != io.EOF {
				return fmt.Errorf("encrypted backup has trailing data")
			}
			return nil
		}
		if size > encryptedChunkSize || counter == ^uint32(0) {
			return fmt.Errorf("invalid encrypted backup chunk")
		}
		sealed := make([]byte, int(size)+aead.Overhead())
		if _, err := io.ReadFull(src, sealed); err != nil {
			return fmt.Errorf("truncated encrypted backup chunk: %w", err)
		}
		nonce := make([]byte, aead.NonceSize())
		copy(nonce, prefix[:])
		binary.BigEndian.PutUint32(nonce[8:], counter)
		aad := make([]byte, 8)
		binary.BigEndian.PutUint32(aad[:4], counter)
		binary.BigEndian.PutUint32(aad[4:], size)
		plain, err := aead.Open(nil, nonce, sealed, aad)
		if err != nil {
			return fmt.Errorf("backup authentication failed at chunk %d: %w", counter, err)
		}
		if _, err := dst.Write(plain); err != nil {
			return err
		}
		counter++
	}
}

func isEncryptedArchive(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	magic := make([]byte, len(encryptedArchiveMagic))
	n, err := io.ReadFull(f, magic)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if n != len(encryptedArchiveMagic) {
		return false, nil
	}
	for i := range encryptedArchiveMagic {
		if magic[i] != encryptedArchiveMagic[i] {
			return false, nil
		}
	}
	return true, nil
}
