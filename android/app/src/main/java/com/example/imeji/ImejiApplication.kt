package com.example.imeji

import android.app.Application
import coil.ImageLoader
import coil.ImageLoaderFactory
import coil.decode.ImageDecoderDecoder
import coil.disk.DiskCache
import coil.memory.MemoryCache
import com.example.imeji.data.OfflineMediaFetcher
import com.example.imeji.data.OfflineMediaKeyer
import com.example.imeji.data.OfflineRepository
import com.example.imeji.data.SettingsRepository
import com.example.imeji.data.dataStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import java.io.File

private val applicationScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

class ImejiApplication : Application(), ImageLoaderFactory {

    // Single shared OkHttpClient (shared ConnectionPool and Dispatcher thread pool)
    val baseOkHttpClient: OkHttpClient by lazy {
        OkHttpClient.Builder().build()
    }

    val settingsRepository by lazy {
        SettingsRepository(dataStore, applicationScope)
    }

    val offlineRepository by lazy {
        OfflineRepository(settingsRepository, baseOkHttpClient)
    }

    val apiClient by lazy {
        ApiClient(baseOkHttpClient, settingsRepository)
    }

    val imejiApiService: ImejiApiService by lazy {
        apiClient.createService()
    }

    override fun onCreate() {
        super.onCreate()
        applicationScope.launch {
            offlineRepository.loadIndex(this@ImejiApplication)
        }
    }

    override fun newImageLoader(): ImageLoader {
        // Share baseOkHttpClient's connection pool & dispatcher via newBuilder()
        val coilOkHttpClient = baseOkHttpClient.newBuilder()
            .addInterceptor { chain ->
                if (DuressState.isActive) {
                    return@addInterceptor Response.Builder()
                        .request(chain.request())
                        .protocol(Protocol.HTTP_1_1)
                        .code(200)
                        .message("OK")
                        .body(ByteArray(0).toResponseBody())
                        .build()
                }

                // Read cached API key without blocking on DataStore
                val apiKey = settingsRepository.currentApiKey
                val newRequest = chain.request().newBuilder().apply {
                    apiKey?.let { header("X-Api-Key", it) }
                }.build()

                chain.proceed(newRequest)
            }
            .build()

        return ImageLoader.Builder(this)
            .okHttpClient(coilOkHttpClient)
            .memoryCache {
                MemoryCache.Builder(this)
                    .maxSizePercent(0.20) // Cap RAM cache at 20% of available heap
                    .build()
            }
            .diskCache {
                DiskCache.Builder()
                    .directory(File(cacheDir, "image_cache"))
                    .maxSizeBytes(100L * 1024L * 1024L) // 100 MB disk cache cap
                    .build()
            }
            .components {
                add(ImageDecoderDecoder.Factory())
                add(OfflineMediaKeyer())
                add(OfflineMediaFetcher.Factory())
            }
            .crossfade(true)
            .build()
    }
}
