package com.example.imeji

import android.app.Application
import android.content.ComponentCallbacks2
import coil.Coil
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
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import java.io.File

private val applicationScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

class ImejiApplication : Application(), ImageLoaderFactory {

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

    @OptIn(ExperimentalCoroutinesApi::class)
    override fun newImageLoader(): ImageLoader {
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

                val apiKey = settingsRepository.currentApiKey
                val newRequest = chain.request().newBuilder().apply {
                    apiKey?.let { header("X-Api-Key", it) }
                }.build()

                chain.proceed(newRequest)
            }
            .build()

        return ImageLoader.Builder(this)
            .okHttpClient(coilOkHttpClient)
            // Use RGB_565 (2 bytes/px) for opaque images to halve bitmap RAM usage
            .allowRgb565(true)
            // Limit concurrent bitmap decodes & fetches to prevent OOM spikes during fast scrolling
            .decoderDispatcher(Dispatchers.IO.limitedParallelism(2))
            .fetcherDispatcher(Dispatchers.IO.limitedParallelism(3))
            .memoryCache {
                MemoryCache.Builder(this)
                    .maxSizePercent(0.12) // Conservative 12% heap cap
                    .build()
            }
            .diskCache {
                DiskCache.Builder()
                    .directory(File(cacheDir, "image_cache"))
                    .maxSizeBytes(100L * 1024L * 1024L)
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

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        if (level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW) {
            Coil.imageLoader(this).memoryCache?.clear()
        }
    }

    override fun onLowMemory() {
        super.onLowMemory()
        Coil.imageLoader(this).memoryCache?.clear()
    }
}
