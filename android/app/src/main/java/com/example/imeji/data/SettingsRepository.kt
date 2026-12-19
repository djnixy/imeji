package com.example.imeji.data

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.floatPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.core.stringSetPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.asSharedFlow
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
        val API_LIST = stringSetPreferencesKey("api_list")
        val ZOOM_LEVEL = floatPreferencesKey("zoom_level")
        val PASSCODE = stringPreferencesKey("passcode")
        val OFFLINE_STORAGE_LIMIT_GB = floatPreferencesKey("offline_storage_limit_gb")
        val OFFLINE_CACHE_MODE = stringPreferencesKey("offline_cache_mode")
    }

    private val DEFAULT_API_LIST = listOf(
        "http://100.82.180.95:3602",
        "http://100.82.180.95:3532"
    )

    private val DEFAULT_API_KEYS = mapOf(
        "http://100.82.180.95:3602" to "vuvur_dev",
        "http://100.82.180.95:3532" to "vuvur_prod"
    )

    private val DEFAULT_API_ALIASES = mapOf(
        "http://100.82.180.95:3602" to "home-dev",
        "http://100.82.180.95:3532" to "home-prod"
    )

    // Non-blocking in-memory cache for OkHttp/Coil interceptors
    @Volatile
    var currentApiUrl: String = DEFAULT_API_LIST.first()
        private set

    @Volatile
    var currentApiKey: String? = DEFAULT_API_KEYS[DEFAULT_API_LIST.first()]
        private set

    val activeApiUrlFlow: Flow<String> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.ACTIVE_API_URL] ?: DEFAULT_API_LIST.first()
    }

    val apiListFlow: Flow<List<String>> = dataStore.data.map { preferences ->
        preferences[PreferencesKeys.API_LIST]?.toList()?.takeIf { it.isNotEmpty() } ?: DEFAULT_API_LIST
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
            activeApiUrlFlow.collect { url ->
                currentApiUrl = url
                currentApiKey = DEFAULT_API_KEYS[url]
            }
        }
    }

    suspend fun getActiveApiUrl(): String {
        return activeApiUrlFlow.first()
    }

    fun getApiKeyForUrl(url: String): String? {
        return DEFAULT_API_KEYS[url]
    }

    fun getAliasForUrl(url: String): String {
        return DEFAULT_API_ALIASES[url] ?: url
    }

    suspend fun saveApiUrl(url: String) {
        currentApiUrl = url
        currentApiKey = DEFAULT_API_KEYS[url]
        dataStore.edit { preferences ->
            preferences[PreferencesKeys.ACTIVE_API_URL] = url
        }
        _apiChanged.emit(url)
        _refreshTrigger.tryEmit(Unit)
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

    suspend fun addApiUrlToList(url: String) {
        dataStore.edit { preferences ->
            val currentList = preferences[PreferencesKeys.API_LIST]?.toMutableSet() ?: mutableSetOf()
            currentList.add(url)
            preferences[PreferencesKeys.API_LIST] = currentList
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
