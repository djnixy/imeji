package com.example.imeji.data

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import com.example.imeji.DuressState
import com.example.imeji.MediaFile
import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean
import javax.crypto.AEADBadTagException
import javax.crypto.SecretKey

class StorageQuotaExceededException(limitGb: Float) :
    Exception("Offline storage quota of ${limitGb}GB exceeded")

class WrongPasscodeException :
    Exception("Wrong passcode — cannot decrypt cached files")

class OfflineRepository(
    private val settingsRepository: SettingsRepository,
    private val httpClient: OkHttpClient
) {

    companion object {
        private const val MEDIA_SUBDIR = "offline"
        private const val SALT_FILE = "salt.bin"
        private const val INDEX_FILE = "index.json"

        private val IMAGE_TYPES = setOf("image", "gif")
        private const val JPEG_QUALITY = 85
        private const val MAX_IMAGE_DIMENSION = 1600
        private const val MAX_CONCURRENT_DOWNLOADS = 1
        private const val MAX_CONCURRENT_DECRYPTS = 2
    }

    private val gson = Gson()
    private val indexType = object : TypeToken<List<OfflineMediaItem>>() {}.type

    // Limits concurrent offline downloads/encryptions to prevent OOM spikes in "ALL" cache mode
    private val downloadSemaphore = Semaphore(MAX_CONCURRENT_DOWNLOADS)
    private val decryptSemaphore = Semaphore(MAX_CONCURRENT_DECRYPTS)
    private val indexMutex = Mutex()
    private val inFlightIds = mutableSetOf<Int>()
    private val indexLoaded = AtomicBoolean(false)

    // In-memory cache of PBKDF2-derived key to avoid repeated 100k-iteration derivations
    private val keyLock = Any()
    private var cachedPasscode: String? = null
    private var cachedSalt: ByteArray? = null
    private var cachedSecretKey: SecretKey? = null

    private val _offlineItemsFlow = MutableStateFlow<List<OfflineMediaItem>>(emptyList())
    val offlineItemsFlow: StateFlow<List<OfflineMediaItem>> = _offlineItemsFlow.asStateFlow()

    /**
     * Loads the persisted index from disk into the StateFlow once.
     * In duress mode this is skipped so the flow stays empty.
     */
    fun loadIndex(context: Context, force: Boolean = false) {
        if (DuressState.isActive) return
        if (!force && !indexLoaded.compareAndSet(false, true)) return

        val indexFile = File(getBaseDir(context), INDEX_FILE)
        if (indexFile.exists()) {
            try {
                val json = indexFile.readText()
                val items: List<OfflineMediaItem> = gson.fromJson(json, indexType) ?: emptyList()
                _offlineItemsFlow.value = items
            } catch (e: Exception) {
                indexLoaded.set(false)
                e.printStackTrace()
            }
        }
    }

    /**
     * Streams download, optionally downsamples/compresses still images, streams AES-GCM encryption,
     * and enforces the storage quota safely with bounded concurrency.
     */
    suspend fun saveMediaOffline(
        context: Context,
        mediaFile: MediaFile,
        apiUrl: String,
        apiKey: String?
    ): Result<Unit> = runCatching {
        if (DuressState.isActive) return@runCatching

        // Fast skip if already cached or currently being downloaded
        val shouldProceed = indexMutex.withLock {
            if (_offlineItemsFlow.value.any { it.id == mediaFile.id } || mediaFile.id in inFlightIds) {
                false
            } else {
                inFlightIds.add(mediaFile.id)
                true
            }
        }
        if (!shouldProceed) return@runCatching

        try {
            downloadSemaphore.withPermit {
                withContext(Dispatchers.IO) {
                    val passcode = settingsRepository.passcodeFlow.first()
                        ?: throw IllegalStateException("No passcode set — please set a passcode in Settings before caching offline media.")

                    val key = getOrCreateKey(context, passcode)
                    val mediaUrl = "$apiUrl/api/stream/${mediaFile.id}"
                    val mediaDir = getMediaDir(context)
                    val fileName = UUID.randomUUID().toString()
                    val tempEncryptedFile = File(context.cacheDir, "enc_tmp_$fileName")

                    try {
                        val isStillImage = mediaFile.type.equals("image", ignoreCase = true)
                        streamDownloadAndEncrypt(
                            url = mediaUrl,
                            apiKey = apiKey,
                            key = key,
                            compressStillImage = isStillImage,
                            cacheDir = context.cacheDir,
                            destEncryptedFile = tempEncryptedFile
                        )

                        val encryptedSize = tempEncryptedFile.length()
                        val limitGb = settingsRepository.offlineStorageLimitGbFlow.first()
                        val limitBytes = (limitGb * 1024.0 * 1024.0 * 1024.0).toLong()

                        indexMutex.withLock {
                            var updatedIndex = _offlineItemsFlow.value
                            if (updatedIndex.any { it.id == mediaFile.id }) {
                                tempEncryptedFile.delete()
                                return@withLock
                            }

                            var currentUsed = updatedIndex.sumOf { it.sizeBytes }
                            if (currentUsed + encryptedSize > limitBytes) {
                                val sortedByOldest = updatedIndex.sortedBy { it.savedAt }.toMutableList()
                                while (currentUsed + encryptedSize > limitBytes && sortedByOldest.isNotEmpty()) {
                                    val oldest = sortedByOldest.removeAt(0)
                                    File(mediaDir, oldest.fileName).delete()
                                    currentUsed -= oldest.sizeBytes
                                }
                                updatedIndex = sortedByOldest.toList()
                                if (currentUsed + encryptedSize > limitBytes) {
                                    tempEncryptedFile.delete()
                                    throw StorageQuotaExceededException(limitGb)
                                }
                            }

                            val finalFile = File(mediaDir, fileName)
                            if (!tempEncryptedFile.renameTo(finalFile)) {
                                tempEncryptedFile.inputStream().use { input ->
                                    finalFile.outputStream().use { output ->
                                        input.copyTo(output)
                                    }
                                }
                                tempEncryptedFile.delete()
                            }

                            val newItem = OfflineMediaItem(
                                id = mediaFile.id,
                                fileName = fileName,
                                type = mediaFile.type,
                                width = mediaFile.width,
                                height = mediaFile.height,
                                savedAt = System.currentTimeMillis(),
                                sizeBytes = finalFile.length()
                            )
                            val newIndex = updatedIndex + newItem
                            persistIndex(context, newIndex)
                            _offlineItemsFlow.value = newIndex
                        }
                    } catch (e: Exception) {
                        tempEncryptedFile.delete()
                        throw e
                    }
                }
            }
        } finally {
            indexMutex.withLock {
                inFlightIds.remove(mediaFile.id)
            }
        }
    }

    /**
     * Streams decryption of a cached item directly to a temporary file on disk.
     * Caller is responsible for deleting the returned [File] after use.
     */
    suspend fun decryptToTempFile(
        context: Context,
        item: OfflineMediaItem,
        uniqueTempName: Boolean = false
    ): File = decryptSemaphore.withPermit { withContext(Dispatchers.IO) {
        if (DuressState.isActive) throw IllegalStateException("Decryption unavailable")

        val passcode = settingsRepository.passcodeFlow.first()
            ?: throw IllegalStateException("No passcode set.")
        val key = loadExistingKey(context, passcode)
            ?: throw IllegalStateException("No salt file found — cache may have been deleted.")

        val encryptedFile = File(getMediaDir(context), item.fileName)
        val ext = if (item.type.lowercase() in IMAGE_TYPES) "jpg" else "mp4"
        val suffix = if (uniqueTempName) "_${UUID.randomUUID()}" else ""
        val tempFile = File(context.cacheDir, "offline_temp_${item.id}$suffix.$ext")

        try {
            BufferedInputStream(FileInputStream(encryptedFile)).use { input ->
                BufferedOutputStream(FileOutputStream(tempFile)).use { output ->
                    CryptoManager.decryptStream(input, output, key)
                }
            }
            tempFile
        } catch (e: AEADBadTagException) {
            tempFile.delete()
            throw WrongPasscodeException()
        } catch (e: Exception) {
            tempFile.delete()
            throw e
        }
    } }

    suspend fun deleteOfflineItem(context: Context, item: OfflineMediaItem) {
        withContext(Dispatchers.IO) {
            indexMutex.withLock {
                File(getMediaDir(context), item.fileName).delete()
                val newIndex = _offlineItemsFlow.value.filterNot { it.id == item.id }
                persistIndex(context, newIndex)
                _offlineItemsFlow.value = newIndex
            }
        }
    }

    suspend fun clearAllOfflineMedia(context: Context) {
        withContext(Dispatchers.IO) {
            indexMutex.withLock {
                getMediaDir(context).listFiles()?.forEach { it.delete() }
                File(getBaseDir(context), INDEX_FILE).delete()
                File(getBaseDir(context), SALT_FILE).delete()
                _offlineItemsFlow.value = emptyList()
                indexLoaded.set(false)
                synchronized(keyLock) {
                    cachedPasscode = null
                    cachedSalt = null
                    cachedSecretKey = null
                }
            }
        }
    }

    fun getTotalUsedBytes(context: Context): Long {
        return getMediaDir(context).listFiles()?.sumOf { it.length() } ?: 0L
    }

    suspend fun migrateFromOldInternalStorage(context: Context) {
        withContext(Dispatchers.IO) {
            val oldDir = File(context.filesDir, "offline")
            if (oldDir.exists() && (oldDir.listFiles()?.isNotEmpty() == true)) {
                oldDir.deleteRecursively()
                settingsRepository.clearOfflineIndex()
            }
        }
    }

    // ---------------------------------------------------------------------------
    // Directory & Key helpers
    // ---------------------------------------------------------------------------

    private fun getBaseDir(context: Context): File {
        val base = context.getExternalFilesDir(null) ?: context.filesDir
        return File(base, "imeji").also { it.mkdirs() }
    }

    private fun getMediaDir(context: Context): File =
        File(getBaseDir(context), MEDIA_SUBDIR).also { it.mkdirs() }

    private fun loadExistingKey(context: Context, passcode: String): SecretKey? {
        val saltFile = File(getBaseDir(context), SALT_FILE)
        if (!saltFile.exists()) return null
        val salt = saltFile.readBytes()
        return getCachedOrDeriveKey(passcode, salt)
    }

    private fun getOrCreateKey(context: Context, passcode: String): SecretKey {
        val saltFile = File(getBaseDir(context), SALT_FILE)
        val salt = if (saltFile.exists()) {
            saltFile.readBytes()
        } else {
            CryptoManager.generateSalt().also { saltFile.writeBytes(it) }
        }
        return getCachedOrDeriveKey(passcode, salt)
    }

    private fun getCachedOrDeriveKey(passcode: String, salt: ByteArray): SecretKey {
        synchronized(keyLock) {
            val existingKey = cachedSecretKey
            if (existingKey != null && cachedPasscode == passcode && cachedSalt.contentEquals(salt)) {
                return existingKey
            }
            val derived = CryptoManager.deriveKey(passcode, salt)
            cachedPasscode = passcode
            cachedSalt = salt.copyOf()
            cachedSecretKey = derived
            return derived
        }
    }

    private fun persistIndex(context: Context, items: List<OfflineMediaItem>) {
        val json = gson.toJson(items)
        File(getBaseDir(context), INDEX_FILE).writeText(json)
    }

    // ---------------------------------------------------------------------------
    // Streaming download + optional image downsampling/compression + encryption
    // ---------------------------------------------------------------------------

    private fun streamDownloadAndEncrypt(
        url: String,
        apiKey: String?,
        key: SecretKey,
        compressStillImage: Boolean,
        cacheDir: File,
        destEncryptedFile: File
    ) {
        val requestBuilder = Request.Builder().url(url)
        apiKey?.let { requestBuilder.header("X-Api-Key", it) }

        httpClient.newCall(requestBuilder.build()).execute().use { response ->
            if (!response.isSuccessful) {
                throw Exception("Failed to download media: HTTP ${response.code}")
            }
            val body = response.body ?: throw Exception("Empty response body")

            if (!compressStillImage) {
                // Videos & GIFs: stream straight from network -> AES-GCM -> disk
                body.byteStream().use { netIn ->
                    BufferedOutputStream(FileOutputStream(destEncryptedFile)).use { fileOut ->
                        CryptoManager.encryptStream(netIn, fileOut, key)
                    }
                }
            } else {
                // Still images: write raw stream to temp file, downsample + JPEG compress, then stream-encrypt
                val rawTemp = File(cacheDir, "dl_raw_${UUID.randomUUID()}.tmp")
                val compressedTemp = File(cacheDir, "dl_cmp_${UUID.randomUUID()}.jpg")
                try {
                    body.byteStream().use { netIn ->
                        BufferedOutputStream(FileOutputStream(rawTemp)).use { rawOut ->
                            netIn.copyTo(rawOut)
                        }
                    }

                    val sourceToEncrypt = if (compressAndDownsampleImage(rawTemp, compressedTemp)) {
                        compressedTemp
                    } else {
                        rawTemp
                    }

                    BufferedInputStream(FileInputStream(sourceToEncrypt)).use { fileIn ->
                        BufferedOutputStream(FileOutputStream(destEncryptedFile)).use { fileOut ->
                            CryptoManager.encryptStream(fileIn, fileOut, key)
                        }
                    }
                } finally {
                    rawTemp.delete()
                    compressedTemp.delete()
                }
            }
        }
    }

    /**
     * Decodes image bounds first, calculates a power-of-two inSampleSize so the decoded bitmap
     * fits within [MAX_IMAGE_DIMENSION], compresses as JPEG, and recycles the bitmap immediately.
     */
    private fun compressAndDownsampleImage(sourceFile: File, destFile: File): Boolean {
        val boundsOptions = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeFile(sourceFile.absolutePath, boundsOptions)
        val srcWidth = boundsOptions.outWidth
        val srcHeight = boundsOptions.outHeight
        if (srcWidth <= 0 || srcHeight <= 0) return false

        var sampleSize = 1
        while (srcWidth / sampleSize > MAX_IMAGE_DIMENSION || srcHeight / sampleSize > MAX_IMAGE_DIMENSION) {
            sampleSize *= 2
        }

        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            inPreferredConfig = Bitmap.Config.RGB_565 // 2 bytes/px instead of 4 bytes/px for opaque JPEG output
        }
        val bitmap = BitmapFactory.decodeFile(sourceFile.absolutePath, decodeOptions) ?: return false
        return try {
            BufferedOutputStream(FileOutputStream(destFile)).use { out ->
                bitmap.compress(Bitmap.CompressFormat.JPEG, JPEG_QUALITY, out)
            }
            true
        } finally {
            bitmap.recycle()
        }
    }
}
