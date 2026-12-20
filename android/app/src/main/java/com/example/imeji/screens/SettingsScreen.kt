package com.example.imeji.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import java.util.Locale
import kotlin.math.roundToInt

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(viewModel: SettingsViewModel = viewModel()) {
    val state by viewModel.uiState.collectAsState()
    var showApiDropdown by remember { mutableStateOf(false) }
    var showAddServerDialog by remember { mutableStateOf(false) }
    var showClearCacheDialog by remember { mutableStateOf(false) }
    var showClearOfflineDialog by remember { mutableStateOf(false) }

    val snackbarHostState = remember { SnackbarHostState() }

    val message = state.message
    LaunchedEffect(message) {
        if (message != null) {
            snackbarHostState.showSnackbar(message)
            viewModel.clearMessage()
        }
    }

    if (showAddServerDialog) {
        var serverAlias by remember { mutableStateOf("") }
        var serverUrl by remember { mutableStateOf("") }
        var serverApiKey by remember { mutableStateOf("") }

        AlertDialog(
            onDismissRequest = { showAddServerDialog = false },
            title = { Text("Add Server") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedTextField(
                        value = serverAlias,
                        onValueChange = { serverAlias = it },
                        label = { Text("Name / Alias (optional)") },
                        placeholder = { Text("e.g. home-nas") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                    OutlinedTextField(
                        value = serverUrl,
                        onValueChange = { serverUrl = it },
                        label = { Text("Server URL") },
                        placeholder = { Text("http://192.168.1.10:3532") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                        modifier = Modifier.fillMaxWidth()
                    )
                    OutlinedTextField(
                        value = serverApiKey,
                        onValueChange = { serverApiKey = it },
                        label = { Text("API Key (optional)") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth()
                    )
                }
            },
            confirmButton = {
                TextButton(
                    enabled = serverUrl.isNotBlank(),
                    onClick = {
                        viewModel.addServer(
                            alias = serverAlias,
                            rawUrl = serverUrl,
                            apiKey = serverApiKey
                        )
                        showAddServerDialog = false
                    }
                ) {
                    Text("Add")
                }
            },
            dismissButton = {
                TextButton(onClick = { showAddServerDialog = false }) {
                    Text("Cancel")
                }
            }
        )
    }

    if (showClearCacheDialog) {
        AlertDialog(
            onDismissRequest = { showClearCacheDialog = false },
            title = { Text("Confirm Clear Cache") },
            text = { Text("Are you sure you want to clear all caches and re-scan? This action cannot be undone.") },
            confirmButton = {
                TextButton(
                    onClick = {
                        viewModel.runCacheCleanup()
                        showClearCacheDialog = false
                    }
                ) {
                    Text("Confirm")
                }
            },
            dismissButton = {
                TextButton(onClick = { showClearCacheDialog = false }) {
                    Text("Cancel")
                }
            }
        )
    }

    if (showClearOfflineDialog) {
        AlertDialog(
            onDismissRequest = { showClearOfflineDialog = false },
            title = { Text("Confirm Clear Offline Cache") },
            text = { Text("Are you sure you want to delete all offline media? This action cannot be undone.") },
            confirmButton = {
                TextButton(
                    onClick = {
                        viewModel.clearOfflineCache()
                        showClearOfflineDialog = false
                    }
                ) {
                    Text("Confirm")
                }
            },
            dismissButton = {
                TextButton(onClick = { showClearOfflineDialog = false }) {
                    Text("Cancel")
                }
            }
        )
    }

    Scaffold(snackbarHost = { SnackbarHost(snackbarHostState) }) { padding ->
        if (state.isLoading) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator()
            }
            return@Scaffold
        }

        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp)
        ) {

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text("API Endpoint", style = MaterialTheme.typography.titleMedium)
                OutlinedButton(onClick = { showAddServerDialog = true }) {
                    Icon(Icons.Default.Add, contentDescription = "Add Server")
                    Spacer(Modifier.width(4.dp))
                    Text("Add Server")
                }
            }

            ExposedDropdownMenuBox(
                expanded = showApiDropdown,
                onExpandedChange = { showApiDropdown = !showApiDropdown }
            ) {
                OutlinedTextField(
                    value = state.apiAliases[state.activeApi] ?: state.activeApi,
                    onValueChange = {},
                    label = { Text("Active Server") },
                    supportingText = { Text(state.activeApi) },
                    readOnly = true,
                    trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = showApiDropdown) },
                    modifier = Modifier
                        .fillMaxWidth()
                        .menuAnchor()
                )
                ExposedDropdownMenu(
                    expanded = showApiDropdown,
                    onDismissRequest = { showApiDropdown = false }
                ) {
                    state.servers.forEach { server ->
                        DropdownMenuItem(
                            text = {
                                Column {
                                    Text(server.alias)
                                    Text(
                                        text = server.url,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant
                                    )
                                }
                            },
                            trailingIcon = if (state.servers.size > 1) {
                                {
                                    IconButton(onClick = {
                                        viewModel.removeServer(server.url)
                                        showApiDropdown = false
                                    }) {
                                        Icon(
                                            Icons.Default.Delete,
                                            contentDescription = "Remove ${server.alias}"
                                        )
                                    }
                                }
                            } else null,
                            onClick = {
                                viewModel.saveSettings(server.url)
                                showApiDropdown = false
                            }
                        )
                    }
                }
            }

            Text("Double-Tap Zoom Level", style = MaterialTheme.typography.titleMedium)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Slider(
                    value = state.zoomLevel,
                    onValueChange = { viewModel.saveZoomLevel(it) },
                    valueRange = 2f..5f,
                    steps = 5,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "${(state.zoomLevel * 10).roundToInt() / 10f}x",
                    modifier = Modifier.padding(start = 16.dp)
                )
            }

            Text(
                "Offline Storage Settings",
                style = MaterialTheme.typography.titleMedium,
                modifier = Modifier.padding(top = 8.dp)
            )

            val usedGb = state.usedOfflineStorageBytes / (1024.0 * 1024.0 * 1024.0)
            Text(
                text = String.format(Locale.getDefault(), "Used: %.2f GB / %.1f GB", usedGb, state.offlineStorageLimitGb),
                style = MaterialTheme.typography.bodyMedium
            )

            OutlinedTextField(
                value = state.offlineStorageLimitGb.toString(),
                onValueChange = { newValue ->
                    newValue.toFloatOrNull()?.let {
                        if (it in 0.5f..500f) viewModel.saveOfflineStorageLimit(it)
                    }
                },
                label = { Text("Storage Limit (GB)") },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.fillMaxWidth()
            )

            var showCacheModeDropdown by remember { mutableStateOf(false) }
            ExposedDropdownMenuBox(
                expanded = showCacheModeDropdown,
                onExpandedChange = { showCacheModeDropdown = !showCacheModeDropdown }
            ) {
                OutlinedTextField(
                    value = if (state.offlineCacheMode == "ALL") "Cache All (On Screen)" else "Cache on Tap",
                    onValueChange = {},
                    label = { Text("Cache Mode") },
                    readOnly = true,
                    trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = showCacheModeDropdown) },
                    modifier = Modifier
                        .fillMaxWidth()
                        .menuAnchor()
                )
                ExposedDropdownMenu(
                    expanded = showCacheModeDropdown,
                    onDismissRequest = { showCacheModeDropdown = false }
                ) {
                    DropdownMenuItem(
                        text = { Text("Cache on Tap") },
                        onClick = {
                            viewModel.saveOfflineCacheMode("ON_VIEW")
                            showCacheModeDropdown = false
                        }
                    )
                    DropdownMenuItem(
                        text = { Text("Cache All (On Screen)") },
                        onClick = {
                            viewModel.saveOfflineCacheMode("ALL")
                            showCacheModeDropdown = false
                        }
                    )
                }
            }

            Button(
                onClick = { showClearOfflineDialog = true },
                colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.secondary),
                modifier = Modifier.fillMaxWidth()
            ) {
                Text("Clear Offline Cache")
            }

            Spacer(modifier = Modifier.height(8.dp))

            Button(
                onClick = { showClearCacheDialog = true },
                colors = ButtonDefaults.buttonColors(containerColor = MaterialTheme.colorScheme.error),
                modifier = Modifier.fillMaxWidth()
            ) {
                Text("Clear All Caches & Re-Scan")
            }
        }
    }
}
