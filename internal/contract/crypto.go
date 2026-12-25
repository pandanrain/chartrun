package contract

// SecretCipher encrypts and decrypts datasource credentials at rest.
type SecretCipher interface {
	Encrypt(plaintext []byte) (string, error)
	Decrypt(ciphertext string) ([]byte, error)
	EncryptMap(secrets map[string]string) (string, error)
	DecryptMap(ciphertext string) (map[string]string, error)
}
