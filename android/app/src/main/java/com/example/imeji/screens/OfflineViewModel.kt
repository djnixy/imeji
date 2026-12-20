package com.example.imeji.screens

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.example.imeji.MediaFile
import com.example.imeji.ImejiApplication
import com.example.imeji.data.OfflineMediaItem
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import java.io.File

class OfflineViewModel(application: Application) : AndroidViewModel(application) {

    private val app = application as ImejiApplication
    private val offlineRepo = app.offlineRepository

    init {
        loadIndex()
    }

    fun loadIndex() {
        viewModelScope.launch(Dispatchers.IO) {
            offlineRepo.loadIndex(app)
        }
    }

    val offlineItems: StateFlow<List<OfflineMediaItem>> = offlineRepo.offlineItemsFlow
        .stateIn(
            scope = viewModelScope,
            started = SharingStarted.WhileSubscribed(5000),
            initialValue = emptyList()
        )

    val usedStorageBytes: StateFlow<Long> = offlineRepo.offlineItemsFlow
        .map { items -> items.sumOf { it.sizeBytes } }
        .stateIn(
            scope = viewModelScope,
            started = SharingStarted.WhileSubscribed(5000),
            initialValue = 0L
        )

    // Expose cache mode so screens can decide whether to trigger caching
    val cacheModeFlow: StateFlow<String> = app.settingsRepository.offlineCacheModeFlow
        .stateIn(
            scope = viewModelScope,
            started = SharingStarted.WhileSubscribed(5000),
            initialValue = "ON_VIEW"
        )

    /**
     * Saves a media item offline. Call this from:
     * - GalleryScreen grid items (when mode == "ALL")
     * - ViewerScreen page change (when mode == "ON_VIEW" or always)
     */
    fun saveItem(mediaFile: MediaFile, apiUrl: String, apiKey: String?) {
        viewModelScope.launch(Dispatchers.IO) {
            saveItemSuspending(mediaFile, apiUrl, apiKey)
        }
    }

    /**
     * Cancellable suspend variant for grid items in "ALL" cache mode so scrolling
     * past items cancels pending queued downloads instead of piling up coroutines.
     */
    suspend fun saveItemSuspending(mediaFile: MediaFile, apiUrl: String, apiKey: String?) {
        try {
            offlineRepo.saveMediaOffline(app, mediaFile, apiUrl, apiKey).getOrThrow()
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            android.util.Log.e("OfflineViewModel", "Failed to save media item ${mediaFile.id} offline", e)
        }
    }

    fun deleteItem(item: OfflineMediaItem) {
        viewModelScope.launch(Dispatchers.IO) {
            offlineRepo.deleteOfflineItem(app, item)
        }
    }

    suspend fun decryptToTempFile(item: OfflineMediaItem): File {
        return offlineRepo.decryptToTempFile(app, item)
    }
}


