package com.example.imeji.data

import coil.ImageLoader
import coil.decode.DataSource
import coil.decode.ImageSource
import coil.fetch.FetchResult
import coil.fetch.Fetcher
import coil.fetch.SourceResult
import coil.key.Keyer
import coil.request.Options
import com.example.imeji.ImejiApplication
import okio.FileSystem
import okio.Path.Companion.toOkioPath
import java.io.Closeable

/**
 * Provides a stable Coil memory-cache key for [OfflineMediaItem] so scrolling
 * the offline gallery reuses cached bitmaps instead of re-decrypting on every bind.
 */
class OfflineMediaKeyer : Keyer<OfflineMediaItem> {
    override fun key(data: OfflineMediaItem, options: Options): String {
        return "offline_${data.id}_${data.fileName}"
    }
}

/**
 * Streams decryption of an offline image to a short-lived temp file so Coil can
 * subsample the image directly to the target view size without holding raw or
 * decrypted full-size byte arrays in RAM. The temp file is deleted when Coil closes the source.
 */
class OfflineMediaFetcher(
    private val data: OfflineMediaItem,
    private val options: Options
) : Fetcher {

    override suspend fun fetch(): FetchResult? {
        val isImage = data.type.lowercase().let { it == "image" || it == "gif" }
        if (!isImage) return null

        return try {
            val app = options.context.applicationContext as ImejiApplication
            val tempFile = app.offlineRepository.decryptToTempFile(
                context = options.context,
                item = data,
                uniqueTempName = true
            )

            SourceResult(
                source = ImageSource(
                    file = tempFile.toOkioPath(),
                    fileSystem = FileSystem.SYSTEM,
                    diskCacheKey = null,
                    closeable = Closeable { tempFile.delete() }
                ),
                mimeType = null,
                dataSource = DataSource.DISK
            )
        } catch (e: Exception) {
            e.printStackTrace()
            null
        }
    }

    class Factory : Fetcher.Factory<OfflineMediaItem> {
        override fun create(
            data: OfflineMediaItem,
            options: Options,
            imageLoader: ImageLoader
        ): Fetcher {
            return OfflineMediaFetcher(data, options)
        }
    }
}
