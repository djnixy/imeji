package com.example.imeji.data

import java.io.EOFException
import java.io.InputStream
import java.io.OutputStream
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.SecretKey
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

/**
 * Manages streaming AES-256-GCM encryption/decryption using a PBKDF2-derived key.
 * Uses a fixed 16 KB buffer so large images and videos are never buffered whole in RAM.
 */
object CryptoManager {

    private const val CIPHER_TRANSFORMATION = "AES/GCM/NoPadding"
    private const val KEY_ALGORITHM = "AES"
    private const val KDF_ALGORITHM = "PBKDF2WithHmacSHA256"
    private const val GCM_IV_LENGTH = 12   // bytes
    private const val GCM_TAG_LENGTH = 128 // bits
    private const val KDF_ITERATIONS = 100_000
    private const val KEY_SIZE_BITS = 256
    private const val STREAM_BUFFER_SIZE = 16 * 1024 // 16 KB
    const val SALT_SIZE_BYTES = 16

    fun generateSalt(): ByteArray {
        val salt = ByteArray(SALT_SIZE_BYTES)
        SecureRandom().nextBytes(salt)
        return salt
    }

    fun deriveKey(passcode: String, salt: ByteArray): SecretKey {
        val factory = SecretKeyFactory.getInstance(KDF_ALGORITHM)
        val spec = PBEKeySpec(passcode.toCharArray(), salt, KDF_ITERATIONS, KEY_SIZE_BITS)
        val rawKey = factory.generateSecret(spec).encoded
        spec.clearPassword()
        return SecretKeySpec(rawKey, KEY_ALGORITHM)
    }

    /**
     * Streams [input] through AES-256-GCM into [output].
     * Prepends the 12-byte IV before writing ciphertext + 16-byte GCM authentication tag.
     */
    fun encryptStream(input: InputStream, output: OutputStream, key: SecretKey) {
        val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, key)
        val iv = cipher.iv
        output.write(iv)

        val buffer = ByteArray(STREAM_BUFFER_SIZE)
        while (true) {
            val bytesRead = input.read(buffer)
            if (bytesRead == -1) break
            val encryptedChunk = cipher.update(buffer, 0, bytesRead)
            if (encryptedChunk != null && encryptedChunk.isNotEmpty()) {
                output.write(encryptedChunk)
            }
        }
        val finalChunk = cipher.doFinal()
        if (finalChunk != null && finalChunk.isNotEmpty()) {
            output.write(finalChunk)
        }
        output.flush()
    }

    /**
     * Streams [input] (IV || ciphertext || GCM tag) through AES-256-GCM into [output].
     *
     * @throws javax.crypto.AEADBadTagException if the key is wrong or data is corrupt.
     */
    fun decryptStream(input: InputStream, output: OutputStream, key: SecretKey) {
        val iv = ByteArray(GCM_IV_LENGTH)
        var ivOffset = 0
        while (ivOffset < GCM_IV_LENGTH) {
            val read = input.read(iv, ivOffset, GCM_IV_LENGTH - ivOffset)
            if (read == -1) throw EOFException("Unexpected EOF while reading GCM IV")
            ivOffset += read
        }

        val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(GCM_TAG_LENGTH, iv))

        val buffer = ByteArray(STREAM_BUFFER_SIZE)
        while (true) {
            val bytesRead = input.read(buffer)
            if (bytesRead == -1) break
            val decryptedChunk = cipher.update(buffer, 0, bytesRead)
            if (decryptedChunk != null && decryptedChunk.isNotEmpty()) {
                output.write(decryptedChunk)
            }
        }
        val finalChunk = cipher.doFinal()
        if (finalChunk != null && finalChunk.isNotEmpty()) {
            output.write(finalChunk)
        }
        output.flush()
    }
}
