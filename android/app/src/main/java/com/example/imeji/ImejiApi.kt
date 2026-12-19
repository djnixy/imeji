package com.example.imeji

import com.example.imeji.data.SettingsRepository
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

interface ImejiApiService {
    @GET("/api/gallery")
    suspend fun getFiles(
        @Query("sort") sortBy: String,
        @Query("q") query: String,
        @Query("page") page: Int,
        @Query("group") group: String?,
        @Query("subgroup") subgroup: String?
    ): PaginatedFileResponse

    @GET("/api/gallery/groups")
    suspend fun getGroups(): List<GroupInfo>

    @GET("/api/gallery/subgroups")
    suspend fun getSubgroups(@Query("group") group: String): List<String>

    @GET("/api/scan/status")
    suspend fun getScanStatus(): ScanStatusResponse

    @GET("/api/files/random")
    suspend fun getRandomFiles(@Query("count") count: Int): List<MediaFile>

    @GET("/api/random-single")
    suspend fun getRandomSingle(@Query("q") query: String): MediaFile

    @POST("/api/cache/cleanup")
    suspend fun cleanCache(): CleanupResponse

    @POST("/api/delete/{id}")
    suspend fun deleteMediaItem(@Path("id") mediaId: Int): DeleteResponse
}

class ApiClient(
    private val baseOkHttpClient: OkHttpClient,
    private val repository: SettingsRepository
) {

    companion object {
        private const val DUMMY_URL = "http://localhost/"
    }

    /**
     * Creates a single reusable [ImejiApiService] backed by the shared [baseOkHttpClient]
     * connection pool and dispatcher. Base URL and API key are resolved dynamically per request.
     */
    fun createService(): ImejiApiService {
        val dynamicInterceptor = Interceptor { chain ->
            if (DuressState.isActive) {
                return@Interceptor Response.Builder()
                    .request(chain.request())
                    .protocol(Protocol.HTTP_1_1)
                    .code(200)
                    .message("OK")
                    .body("{}".toResponseBody())
                    .build()
            }

            val newUrl = repository.currentApiUrl.toHttpUrl()
            val apiKey = repository.currentApiKey

            val requestBuilder = chain.request().newBuilder()
                .url(
                    chain.request().url.newBuilder()
                        .scheme(newUrl.scheme)
                        .host(newUrl.host)
                        .port(newUrl.port)
                        .build()
                )

            apiKey?.let {
                requestBuilder.header("X-Api-Key", it)
            }

            chain.proceed(requestBuilder.build())
        }

        // newBuilder() shares the underlying ConnectionPool and Dispatcher
        val client = baseOkHttpClient.newBuilder()
            .addInterceptor(dynamicInterceptor)
            .build()

        val retrofit = Retrofit.Builder()
            .baseUrl(DUMMY_URL)
            .client(client)
            .addConverterFactory(GsonConverterFactory.create())
            .build()

        return retrofit.create(ImejiApiService::class.java)
    }
}
