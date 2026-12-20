package com.example.imeji.data

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.floatPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import com.example.imeji.ServerConfig
import com.google.gson.Gson
import com.google.gson.reflect.TypeToken
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

private val dataStoreScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
val Context.dataStore: DataStore<Preferences> by preferencesDataStore(
    name = "settings",
    scope = dataStoreScope
)

class SettingsRepository(
    private val dataStore: DataStore<Preferences>,
    private val scope: CoroutineScope
) {

    private object PreferencesKeys {
        val ACTIVE_API_URL = stringPreferencesKey("active_api_url")
        val SERVERS_JSON = stringPreferencesKey("servers_json")
        val ZOOM_LEVEL = floatPreferencesKey("zoom_level")
        val PASSCODE = stringPreferencesKey("passcode")
        val OFFLINE_STORAGE_LIMIT_GB = floatPreferencesKey("offline_storage_limit_gb")
        val OFFLINE_CACHE_MODE = stringPreferencesKey("offline_cache_mode")
    }

    private val gson = Gson()
    private val serverListType = object : TypeToken<List<ServerConfig>>() {}.type

    private val DEFAULT_SERVERS = listOf(
        ServerConfig(
            url = "http://100.82.180.95:3602",
            alias = "home-dev",
            apiKey = "vuvur_dev"
        ),
        ServerConfig(
            url = "http://100.82.180.95:3532",
            alias = "home-prod",
            apiKey = "vuvur_prod"
        )
    )

    // Non-blocking in-memory caches for OkHttp/Coil interceptors and UI lookups
    @Volatile
    private var cachedServers: Map<String, ServerConfig> = DEFAULT_SERVERS.associateBy { it.url }

    @Volatile
    var currentApiUrl: String = DEFAULT_SERVERS.first().url
        private set

    @Volatile
    var currentApiKey: String? = DEFAULT_SERVERS.first().apiKey
        private set

    val serversFlow: Flow<List<ServerConfig>> = dataStore.data.map { preferences ->
        val rawJson = preferences[PreferencesKeys.SERVERS_JSON]
        if (rawJson.isNullOrBlank()) {
            DEFAULT_SERVERS
        } else {
            try {
                val parsed: List<ServerConfig>? = gson.fromJson(rawJson, serverListType)
                parsed?.takeIf { it.isNotEmpty() } ?: DEFAULT_SERVERS
            } catch (e: Exception) {
                DEFAULT_SERVERS
            }
        }
    }

    val activeApiUrlFlow: Flow<String> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.ACTIVE_API_URL] ?: DEFAULT_SERVERS.first().url
    }

    val apiListFlow: Flow<List<String>> = serversFlow.map { servers ->
        servers.map { it.url }
    }

    val zoomLevelFlow: Flow<Float> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.ZOOM_LEVEL] ?: 2.5f
    }

    val passcodeFlow: Flow<String?> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.PASSCODE]
    }

    val offlineStorageLimitGbFlow: Flow<Float> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.OFFLINE_STORAGE_LIMIT_GB] ?: 2.0f
    }

    val offlineCacheModeFlow: Flow<String> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.OFFLINE_CACHE_MODE] ?: "ON_VIEW"
    }

    private val _refreshTrigger = MutableSharedFlow<Unit>(replay = 1)
    val refreshTrigger = _refreshTrigger.asSharedFlow()

    private val _apiChanged = MutableSharedFlow<String>()
    val apiChanged = _apiChanged.asSharedFlow()

    private val _zoomChanged = MutableSharedFlow<Float>()
    val zoomChanged = _zoomChanged.asSharedFlow()

    init {
        scope.launch {
            combine(activeApiUrlFlow, serversFlow) { activeUrl, servers ->
                activeUrl to servers
            }.collect { (activeUrl, servers) ->
                val map = servers.associateBy { it.url }
                cachedServers = map
                currentApiUrl = activeUrl
                currentApiKey = map[activeUrl]?.apiKey
            }
        }
    }

    suspend fun getActiveApiUrl(): String {
        return activeApiUrlFlow.first()
    }

    fun getApiKeyForUrl(url: String): String? {
        return cachedServers[url]?.apiKey
    }

    fun getAliasForUrl(url: String): String {
        return cachedServers[url]?.alias?.takeIf { it.isNotBlank() } ?: url
    }

    suspend fun saveApiUrl(url: String) {
        currentApiUrl = url
        currentApiKey = cachedServers[url]?.apiKey
        dataStore.edit { preferences ->
            preferences[PreferencesKeys.ACTIVE_API_URL] = url
        }
        _apiChanged.emit(url)
        _refreshTrigger.tryEmit(Unit)
    }

    /**
     * Adds or updates a server configuration, persists it, and activates it.
     */
    suspend fun addServer(alias: String, rawUrl: String, apiKey: String?): ServerConfig {
        val normalizedUrl = normalizeUrl(rawUrl)
        val cleanAlias = alias.trim().ifEmpty {
            normalizedUrl.removePrefix("http://").removePrefix("https://")
        }
        val cleanKey = apiKey?.trim()?.takeIf { it.isNotEmpty() }
        val newServer = ServerConfig(url = normalizedUrl, alias = cleanAlias, apiKey = cleanKey)

        val currentList = serversFlow.first().toMutableList()
        val existingIndex = currentList.indexOfFirst { it.url == normalizedUrl }
        if (existingIndex >= 0) {
            currentList[existingIndex] = newServer
        } else {
            currentList.add(newServer)
        }

        cachedServers = currentList.associateBy { it.url }
        currentApiUrl = newServer.url
        currentApiKey = newServer.apiKey

        dataStore.edit { preferences ->
            preferences[PreferencesKeys.SERVERS_JSON] = gson.toJson(currentList)
            preferences[PreferencesKeys.ACTIVE_API_URL] = newServer.url
        }

        _apiChanged.emit(newServer.url)
        _refreshTrigger.tryEmit(Unit)
        return newServer
    }

    /**
     * Removes a server configuration. Refuses to delete the last remaining server.
     * If the removed server was active, switches to the first remaining server.
     */
    suspend fun removeServer(url: String): Boolean {
        val currentList = serversFlow.first().toMutableList()
        if (currentList.size <= 1) return false

        val removed = currentList.removeAll { it.url == url }
        if (!removed) return false

        val wasActive = currentApiUrl == url
        val nextActive = if (wasActive) currentList.first() else null

        cachedServers = currentList.associateBy { it.url }
        if (nextActive != null) {
            currentApiUrl = nextActive.url
            currentApiKey = nextActive.apiKey
        }

        dataStore.edit { preferences ->
            preferences[PreferencesKeys.SERVERS_JSON] = gson.toJson(currentList)
            if (nextActive != null) {
                preferences[PreferencesKeys.ACTIVE_API_URL] = nextActive.url
            }
        }

        if (nextActive != null) {
            _apiChanged.emit(nextActive.url)
            _refreshTrigger.tryEmit(Unit)
        }
        return true
    }

    private fun normalizeUrl(raw: String): String {
        val trimmed = raw.trim().trimEnd('/')
        return if (trimmed.startsWith("http://", ignoreCase = true) ||
            trimmed.startsWith("https://", ignoreCase = true)
        ) {
            trimmed
        } else {
            "http://$trimmed"
        }
    }

    suspend fun saveZoomLevel(level: Float) {
        dataStore.edit { preferences ->
            preferences[PreferencesKeys.ZOOM_LEVEL] = level
        }
        _zoomChanged.emit(level)
    }

    suspend fun savePasscode(passcode: String) {
        dataStore.edit { preferences ->
            preferences[PreferencesKeys.PASSCODE] = passcode
        }
    }

    suspend fun triggerRefresh() {
        _refreshTrigger.emit(Unit)
    }

    suspend fun saveOfflineStorageLimitGb(gb: Float) {
        dataStore.edit { preferences ->
            preferences[PreferencesKeys.OFFLINE_STORAGE_LIMIT_GB] = gb
        }
    }

    suspend fun saveOfflineCacheMode(mode: String) {
        dataStore.edit { preferences ->
            preferences[PreferencesKeys.OFFLINE_CACHE_MODE] = mode
        }
    }

    suspend fun clearOfflineIndex() {
        dataStore.edit { preferences ->
            preferences.remove(stringPreferencesKey("offline_index"))
        }
    }
}
