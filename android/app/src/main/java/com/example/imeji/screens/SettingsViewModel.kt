package com.example.imeji.screens

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.example.imeji.ImejiApplication
import com.example.imeji.ServerConfig
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

data class SettingsUiState(
    val isLoading: Boolean = false,
    val activeApi: String = "",
    val servers: List<ServerConfig> = emptyList(),
    val apiList: List<String> = emptyList(),
    val apiAliases: Map<String, String> = emptyMap(),
    val zoomLevel: Float = 2.5f,
    val offlineStorageLimitGb: Float = 2.0f,
    val usedOfflineStorageBytes: Long = 0L,
    val offlineCacheMode: String = "ON_VIEW",
    val message: String? = null
)

class SettingsViewModel(application: Application) : AndroidViewModel(application) {

    private val app = application as ImejiApplication
    private val repository = app.settingsRepository
    private val apiService get() = app.imejiApiService

    private val _uiState = MutableStateFlow(SettingsUiState())
    val uiState = _uiState.asStateFlow()

    init {
        viewModelScope.launch {
            combine(
                combine(
                    repository.activeApiUrlFlow,
                    repository.serversFlow,
                    repository.zoomLevelFlow,
                    ::Triple
                ),
                combine(
                    repository.offlineStorageLimitGbFlow,
                    repository.offlineCacheModeFlow,
                    app.offlineRepository.offlineItemsFlow,
                    ::Triple
                )
            ) { (activeUrl, servers, zoom), (offlineLimit, cacheMode, offlineItems) ->
                val urlList = servers.map { it.url }
                val aliases = servers.associate { it.url to it.alias }
                val usedBytes = offlineItems.sumOf { it.sizeBytes }
                SettingsUiState(
                    activeApi = activeUrl,
                    servers = servers,
                    apiList = urlList,
                    apiAliases = aliases,
                    zoomLevel = zoom,
                    offlineStorageLimitGb = offlineLimit,
                    usedOfflineStorageBytes = usedBytes,
                    offlineCacheMode = cacheMode,
                    message = _uiState.value.message
                )
            }.collect {
                _uiState.value = it
            }
        }
    }

    fun saveSettings(newActiveApi: String) {
        viewModelScope.launch(Dispatchers.IO) {
            repository.saveApiUrl(newActiveApi)
            _uiState.update { it.copy(message = "Switched server!") }
        }
    }

    fun addServer(alias: String, rawUrl: String, apiKey: String?) {
        val trimmed = rawUrl.trim().trimEnd('/')
        val candidate = if (trimmed.startsWith("http://", ignoreCase = true) ||
            trimmed.startsWith("https://", ignoreCase = true)
        ) {
            trimmed
        } else {
            "http://$trimmed"
        }

        if (candidate.toHttpUrlOrNull() == null) {
            _uiState.update { it.copy(message = "Invalid server URL") }
            return
        }

        viewModelScope.launch(Dispatchers.IO) {
            val saved = repository.addServer(alias, candidate, apiKey)
            _uiState.update { it.copy(message = "Added server '${saved.alias}'") }
        }
    }

    fun removeServer(url: String) {
        viewModelScope.launch(Dispatchers.IO) {
            val removed = repository.removeServer(url)
            if (removed) {
                _uiState.update { it.copy(message = "Server removed") }
            } else {
                _uiState.update { it.copy(message = "Cannot remove the last server") }
            }
        }
    }

    fun saveZoomLevel(level: Float) {
        viewModelScope.launch(Dispatchers.IO) {
            repository.saveZoomLevel(level)
        }
    }

    fun runCacheCleanup() {
        viewModelScope.launch(Dispatchers.IO) {
            try {
                val response = apiService.cleanCache()
                _uiState.update { it.copy(message = response.message) }
            } catch (e: Exception) {
                _uiState.update { it.copy(message = "Cleanup failed") }
            }
        }
    }

    fun clearMessage() {
        _uiState.update { it.copy(message = null) }
    }

    fun saveOfflineStorageLimit(gb: Float) {
        viewModelScope.launch(Dispatchers.IO) {
            repository.saveOfflineStorageLimitGb(gb)
        }
    }

    fun saveOfflineCacheMode(mode: String) {
        viewModelScope.launch(Dispatchers.IO) {
            repository.saveOfflineCacheMode(mode)
        }
    }

    fun clearOfflineCache() {
        viewModelScope.launch(Dispatchers.IO) {
            app.offlineRepository.clearAllOfflineMedia(app)
            _uiState.update { it.copy(message = "Offline cache cleared") }
        }
    }
}
