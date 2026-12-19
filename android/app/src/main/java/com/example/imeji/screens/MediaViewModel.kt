package com.example.imeji.screens

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.example.imeji.GalleryUiState
import com.example.imeji.GroupInfo
import com.example.imeji.ImejiApplication
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import retrofit2.HttpException

class MediaViewModel(application: Application) : AndroidViewModel(application) {

    companion object {
        // Caps in-memory gallery items so extended scrolling never grows heap unboundedly
        private const val MAX_CACHED_FILES = 500
    }

    private val app = application as ImejiApplication
    private val repository = app.settingsRepository
    private val apiService get() = app.imejiApiService

    private val _uiState = MutableStateFlow<GalleryUiState>(GalleryUiState.Loading())
    val uiState: StateFlow<GalleryUiState> = _uiState.asStateFlow()

    private var pollingJob: Job? = null
    private var currentSort = "random"
    private var currentQuery = ""
    private var currentGroupTag: String? = null
    private var currentSubgroupTag: String? = null
    private var fetchSubgroupsJob: Job? = null

    init {
        viewModelScope.launch {
            repository.refreshTrigger.collectLatest {
                refresh()
            }
        }
        viewModelScope.launch {
            repository.apiChanged.collectLatest {
                // Single shared apiService dynamically resolves the updated URL and key
                refresh()
            }
        }
        viewModelScope.launch {
            repository.zoomChanged.collect { newZoomLevel ->
                _uiState.update { currentState ->
                    if (currentState is GalleryUiState.Success) {
                        currentState.copy(zoomLevel = newZoomLevel)
                    } else {
                        currentState
                    }
                }
            }
        }
        loadPage(1, isNewSearch = true)
    }

    fun applySearch(query: String) {
        currentQuery = query
        currentGroupTag = null
        currentSubgroupTag = null
        fetchSubgroupsJob?.cancel()
        _uiState.update {
            if (it is GalleryUiState.Success) {
                it.copy(
                    selectedGroupTag = null,
                    selectedSubgroupTag = null,
                    subgroups = emptyList(),
                    isLoadingSubgroups = false
                )
            } else {
                it
            }
        }
        loadPage(1, isNewSearch = true)
    }

    fun applySort(sortBy: String) {
        currentSort = sortBy
        loadPage(1, isNewSearch = true)
    }

    fun applyGroupFilter(groupTag: String?) {
        if (currentGroupTag != groupTag) {
            currentGroupTag = groupTag
            currentSubgroupTag = null
            fetchSubgroupsJob?.cancel()

            _uiState.update { currentState ->
                if (currentState is GalleryUiState.Success) {
                    currentState.copy(
                        selectedGroupTag = groupTag,
                        selectedSubgroupTag = null,
                        subgroups = emptyList(),
                        isLoadingSubgroups = groupTag != null
                    )
                } else {
                    currentState
                }
            }

            if (groupTag != null) {
                fetchSubgroups(groupTag)
            } else {
                loadPage(1, isNewSearch = true)
            }
        }
    }

    fun applySubgroupFilter(subgroupTag: String?) {
        if (currentSubgroupTag != subgroupTag) {
            currentSubgroupTag = subgroupTag
            _uiState.update { currentState ->
                if (currentState is GalleryUiState.Success) {
                    currentState.copy(selectedSubgroupTag = subgroupTag)
                } else {
                    currentState
                }
            }
            loadPage(1, isNewSearch = true)
        }
    }

    private fun fetchSubgroups(groupTag: String) {
        fetchSubgroupsJob?.cancel()
        fetchSubgroupsJob = viewModelScope.launch(Dispatchers.IO) {
            var subgroupsResult: List<String> = emptyList()
            try {
                subgroupsResult = apiService.getSubgroups(groupTag)
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) {
                    return@launch
                }
            } finally {
                _uiState.update { currentState ->
                    if (currentState is GalleryUiState.Success && currentState.selectedGroupTag == groupTag) {
                        currentState.copy(
                            subgroups = subgroupsResult,
                            isLoadingSubgroups = false
                        )
                    } else {
                        currentState
                    }
                }
                loadPage(1, isNewSearch = true)
            }
        }
    }

    fun deleteMediaItem(mediaId: Int) {
        viewModelScope.launch(Dispatchers.IO) {
            try {
                apiService.deleteMediaItem(mediaId)
                _uiState.update { currentState ->
                    if (currentState is GalleryUiState.Success) {
                        currentState.copy(files = currentState.files.filterNot { file -> file.id == mediaId })
                    } else {
                        currentState
                    }
                }
            } catch (e: Exception) {
                e.printStackTrace()
            }
        }
    }

    fun loadPage(page: Int, isNewSearch: Boolean = false) {
        viewModelScope.launch(Dispatchers.IO) {
            val currentStateValue = _uiState.value

            if (currentStateValue is GalleryUiState.Success && currentStateValue.isLoadingNextPage) {
                return@launch
            }
            if (currentStateValue is GalleryUiState.Success && !isNewSearch && page > currentStateValue.totalPages) {
                return@launch
            }

            val activeApiUrl = repository.activeApiUrlFlow.first()
            val activeApiKey = repository.getApiKeyForUrl(activeApiUrl)
            val activeApiAlias = repository.getAliasForUrl(activeApiUrl)
            val zoomLevel = repository.zoomLevelFlow.first()
            val previousSuccessState = currentStateValue as? GalleryUiState.Success
            var groups: List<GroupInfo> = previousSuccessState?.groups ?: emptyList()
            var isLoadingSubgroups = previousSuccessState?.isLoadingSubgroups ?: false
            var currentSubgroupsList = previousSuccessState?.subgroups ?: emptyList()

            if (isNewSearch) {
                _uiState.value = GalleryUiState.Loading(activeApiUrl, activeApiAlias)
                groups = try {
                    apiService.getGroups()
                } catch (e: Exception) {
                    emptyList()
                }
                isLoadingSubgroups = currentGroupTag != null && previousSuccessState?.isLoadingSubgroups == true
                currentSubgroupsList = if (currentGroupTag != null) previousSuccessState?.subgroups ?: emptyList() else emptyList()
            } else if (currentStateValue is GalleryUiState.Success) {
                _uiState.value = currentStateValue.copy(isLoadingNextPage = true)
                isLoadingSubgroups = currentStateValue.isLoadingSubgroups
                currentSubgroupsList = currentStateValue.subgroups
            } else {
                _uiState.value = GalleryUiState.Loading(activeApiUrl, activeApiAlias)
                isLoadingSubgroups = currentGroupTag != null
                currentSubgroupsList = emptyList()
            }

            try {
                val response = apiService.getFiles(
                    sortBy = currentSort,
                    query = currentQuery,
                    page = page,
                    group = currentGroupTag,
                    subgroup = currentSubgroupTag
                )

                _uiState.update { latestState ->
                    val previousFiles = if (isNewSearch || latestState !is GalleryUiState.Success) {
                        emptyList()
                    } else {
                        latestState.files
                    }
                    val mergedFiles = if (isNewSearch) {
                        response.items.take(MAX_CACHED_FILES)
                    } else {
                        val existingIds = previousFiles.mapTo(HashSet(previousFiles.size)) { it.id }
                        val newItems = response.items.filter { it.id !in existingIds }
                        val combined = previousFiles + newItems
                        if (combined.size > MAX_CACHED_FILES) {
                            combined.takeLast(MAX_CACHED_FILES)
                        } else {
                            combined
                        }
                    }

                    val finalSubgroups = (latestState as? GalleryUiState.Success)?.subgroups ?: currentSubgroupsList
                    val finalIsLoadingSubgroups = (latestState as? GalleryUiState.Success)?.isLoadingSubgroups ?: isLoadingSubgroups

                    GalleryUiState.Success(
                        files = mergedFiles,
                        totalPages = response.total_pages,
                        currentPage = response.page,
                        isLoadingNextPage = false,
                        activeApiUrl = activeApiUrl,
                        activeApiAlias = activeApiAlias,
                        activeApiKey = activeApiKey,
                        zoomLevel = zoomLevel,
                        groups = groups,
                        selectedGroupTag = currentGroupTag,
                        subgroups = finalSubgroups,
                        selectedSubgroupTag = currentSubgroupTag,
                        isLoadingSubgroups = finalIsLoadingSubgroups
                    )
                }
            } catch (e: HttpException) {
                handleApiError(e)
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) {
                    _uiState.update {
                        when (it) {
                            is GalleryUiState.Success -> it.copy(isLoadingNextPage = false, isLoadingSubgroups = false)
                            is GalleryUiState.Loading -> GalleryUiState.Error("Load cancelled")
                            else -> it
                        }
                    }
                } else {
                    if (isNewSearch || currentStateValue !is GalleryUiState.Success) {
                        _uiState.value = GalleryUiState.Error(
                            message = e.message ?: "Unknown error loading gallery",
                            activeApiAlias = activeApiAlias
                        )
                    } else {
                        _uiState.update { if (it is GalleryUiState.Success) it.copy(isLoadingNextPage = false) else it }
                    }
                }
            }
        }
    }

    private fun handleApiError(e: HttpException) {
        viewModelScope.launch(Dispatchers.IO) {
            val activeApiUrl = repository.activeApiUrlFlow.first()
            val activeApiAlias = repository.getAliasForUrl(activeApiUrl)
            try {
                val scanStatus = apiService.getScanStatus()
                if (!scanStatus.scan_complete) {
                    _uiState.value = GalleryUiState.Scanning(
                        progress = scanStatus.progress,
                        total = scanStatus.total,
                        activeApiAlias = activeApiAlias
                    )
                    startPollingForScanStatus()
                } else {
                    _uiState.value = GalleryUiState.Error(
                        message = "Error: ${e.code()} ${e.message()}",
                        activeApiAlias = activeApiAlias
                    )
                }
            } catch (innerE: Exception) {
                _uiState.value = GalleryUiState.Error(
                    message = e.message ?: "Failed to connect or get scan status",
                    activeApiAlias = activeApiAlias
                )
            }
        }
    }

    private fun startPollingForScanStatus() {
        if (pollingJob?.isActive == true) return
        pollingJob = viewModelScope.launch(Dispatchers.IO) {
            val activeApiUrl = repository.activeApiUrlFlow.first()
            val activeApiAlias = repository.getAliasForUrl(activeApiUrl)
            while (true) {
                delay(2000)
                try {
                    val status = apiService.getScanStatus()
                    if (status.scan_complete) {
                        refresh()
                        break
                    } else {
                        _uiState.update { currentState ->
                            if (currentState is GalleryUiState.Scanning) {
                                currentState.copy(
                                    progress = status.progress,
                                    total = status.total,
                                    activeApiAlias = activeApiAlias
                                )
                            } else {
                                currentState
                            }
                        }
                    }
                } catch (e: Exception) {
                    delay(5000)
                }
            }
        }
    }

    fun refresh(resetSubgroups: Boolean = true) {
        pollingJob?.cancel()
        fetchSubgroupsJob?.cancel()

        if (resetSubgroups) {
            currentGroupTag = null
            currentSubgroupTag = null
        }
        loadPage(1, isNewSearch = true)
    }
}
