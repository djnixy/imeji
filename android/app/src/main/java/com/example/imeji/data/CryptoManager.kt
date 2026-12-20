package com.example.imeji.data

import java.io.DataInputStream
import java.io.DataOutputStream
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
 * Manages chunked streaming AES-256-GCM encryption/decryption using a PBKDF2-derived key.
 *
 * Java/Android's single-shot AES/GCM/NoPadding buffers the ENTIRE plaintext internally during
 * decryption until doFinal() verifies the tag. Splitting into 64 KB authenticated chunks keeps
 * RAM usage constant (~128 KB) even when decrypting large videos.
 *
 * Legacy files without the "IMJ1" header fall back to single-shot GCM decryption automatically.
 */
object CryptoManager {

    private const val CIPHER_TRANSFORMATION = "AES/GCM/NoPadding"
    private const val KEY_ALGORITHM = "AES"
    private const val KDF_ALGORITHM = "PBKDF2WithHmacSHA256"
    private const val GCM_IV_LENGTH = 12   // bytes
    private const val GCM_TAG_LENGTH = 128 // bits
    private const val KDF_ITERATIONS = 100_000
    private const val KEY_SIZE_BITS = 256
    private const val CHUNK_SIZE = 64 * 1024 // 64 KB chunks
    private const val MAX_CIPHER_CHUNK = CHUNK_SIZE + 64
    private val MAGIC_V1 = byteArrayOf('I'.code.toByte(), 'M'.code.toByte(), 'J'.code.toByte(), '1'.code.toByte())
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
     * Streams [input] in 64 KB chunks, authenticating each chunk independently with AES-256-GCM.
     * Format: MAGIC ("IMJ1") | repeated [ 12-byte IV | 4-byte cipherLen | ciphertext+tag ] | 4-byte 0 sentinel
     */
    fun encryptStream(input: InputStream, output: OutputStream, key: SecretKey) {
        val dataOut = DataOutputStream(output)
        dataOut.write(MAGIC_V1)

        val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
        val plainBuf = ByteArray(CHUNK_SIZE)

        while (true) {
            val bytesRead = readUpTo(input, plainBuf)
            if (bytesRead <= 0) break

            cipher.init(Cipher.ENCRYPT_MODE, key)
            val iv = cipher.iv
            val encrypted = cipher.doFinal(plainBuf, 0, bytesRead)

            dataOut.write(iv)
            dataOut.writeInt(encrypted.size)
            dataOut.write(encrypted)
        }
        // End-of-stream marker: 0-length IV marker not needed if we write a 0 int after checking EOF;
        // we detect EOF cleanly when reading the next IV.
        dataOut.flush()
    }

    /**
     * Streams decryption from [input] into [output].
     * Automatically handles both chunked ("IMJ1") files and legacy single-shot GCM files.
     *
     * @throws javax.crypto.AEADBadTagException if the key is wrong or data is corrupt.
     */
    fun decryptStream(input: InputStream, output: OutputStream, key: SecretKey) {
        val header = ByteArray(4)
        val headerRead = readUpTo(input, header)
        if (headerRead < 4) throw EOFException("Encrypted file too short")

        if (header.contentEquals(MAGIC_V1)) {
            decryptChunkedV1(input, output, key)
        } else {
            decryptLegacySingleShot(header, input, output, key)
        }
    }

    private fun decryptChunkedV1(input: InputStream, output: OutputStream, key: SecretKey) {
        val dataIn = DataInputStream(input)
        val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
        val iv = ByteArray(GCM_IV_LENGTH)

        while (true) {
            val ivRead = readUpTo(dataIn, iv)
            if (ivRead == 0) break // Clean EOF
            if (ivRead < GCM_IV_LENGTH) throw EOFException("Truncated chunk IV")

            val cipherLen = dataIn.readInt()
            if (cipherLen <= 0 || cipherLen > MAX_CIPHER_CHUNK) {
                throw IllegalStateException("Invalid encrypted chunk size: $cipherLen")
            }

            val cipherBuf = ByteArray(cipherLen)
            dataIn.readFully(cipherBuf)

            cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(GCM_TAG_LENGTH, iv))
            val plain = cipher.doFinal(cipherBuf)
            output.write(plain)
        }
        output.flush()
    }

    private fun decryptLegacySingleShot(
        firstFourBytes: ByteArray,
        input: InputStream,
        output: OutputStream,
        key: SecretKey
    ) {
        val iv = ByteArray(GCM_IV_LENGTH)
        System.arraycopy(firstFourBytes, 0, iv, 0, 4)
        var offset = 4
        while (offset < GCM_IV_LENGTH) {
            val read = input.read(iv, offset, GCM_IV_LENGTH - offset)
            if (read == -1) throw EOFException("Unexpected EOF while reading legacy GCM IV")
            offset += read
        }

        val cipher = Cipher.getInstance(CIPHER_TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(GCM_TAG_LENGTH, iv))

        val buffer = ByteArray(16 * 1024)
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

    private fun readUpTo(input: InputStream, buffer: ByteArray): Int {
        var total = 0
        while (total < buffer.size) {
            val read = input.read(buffer, total, buffer.size - total)
            if (read == -1) break
            total += read
        }
        return total
    }
}
