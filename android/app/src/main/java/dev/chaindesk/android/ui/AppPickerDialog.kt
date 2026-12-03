package dev.chaindesk.android.ui

import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

data class InstalledAppEntry(
    val packageName: String,
    val label: String,
    val uid: Int,
    val isSystemApp: Boolean,
)

fun filterAndSortApps(
    apps: List<InstalledAppEntry>,
    query: String,
    showSystem: Boolean,
    selectedPackages: Set<String>,
): List<InstalledAppEntry> {
    val q = query.trim().lowercase()
    return apps
        .filter { app ->
            (showSystem || !app.isSystemApp || app.packageName in selectedPackages) &&
                (q.isEmpty() || app.label.lowercase().contains(q) || app.packageName.lowercase().contains(q))
        }
        .sortedWith(
            compareByDescending<InstalledAppEntry> { it.packageName in selectedPackages }
                .thenBy { it.label.lowercase() }
                .thenBy { it.packageName },
        )
}

private fun loadInstalledApps(context: Context): List<InstalledAppEntry> {
    val pm = context.packageManager
    val selfPkg = context.packageName
    val byPkg = LinkedHashMap<String, ApplicationInfo>()

    val launcherIntent = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
    runCatching { pm.queryIntentActivities(launcherIntent, 0) }.getOrNull()?.forEach { resolve ->
        resolve.activityInfo?.applicationInfo?.let { info ->
            if (info.packageName != selfPkg) byPkg[info.packageName] = info
        }
    }
    runCatching { pm.getInstalledApplications(0) }.getOrNull()?.forEach { info ->
        if (info.packageName != selfPkg) byPkg.putIfAbsent(info.packageName, info)
    }

    return byPkg.values.map { info ->
        val label = runCatching { pm.getApplicationLabel(info).toString() }.getOrDefault(info.packageName)
        val isSys = (info.flags and ApplicationInfo.FLAG_SYSTEM) != 0 &&
            (info.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
        InstalledAppEntry(
            packageName = info.packageName,
            label = label,
            uid = info.uid,
            isSystemApp = isSys,
        )
    }
}

@Composable
fun AppPickerDialog(
    initialSelection: Set<String>,
    onDismiss: () -> Unit,
    onConfirm: (Set<String>) -> Unit,
) {
    val context = LocalContext.current
    var loading by remember { mutableStateOf(true) }
    var allApps by remember { mutableStateOf<List<InstalledAppEntry>>(emptyList()) }
    var searchQuery by remember { mutableStateOf("") }
    var showSystem by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf(initialSelection) }

    LaunchedEffect(Unit) {
        allApps = withContext(Dispatchers.IO) { loadInstalledApps(context) }
        loading = false
    }

    val visibleApps = remember(allApps, searchQuery, showSystem, selected) {
        filterAndSortApps(allApps, searchQuery, showSystem, selected)
    }

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("分应用代理选择器（已选 ${selected.size} 项）") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = searchQuery,
                    onValueChange = { searchQuery = it },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("搜索应用名称或包名") },
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = showSystem, onCheckedChange = { showSystem = it })
                        Text("系统应用", style = MaterialTheme.typography.bodySmall)
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        OutlinedButton(onClick = {
                            selected = selected + visibleApps.map { it.packageName }
                        }) { Text("全选") }
                        OutlinedButton(onClick = { selected = emptySet() }) { Text("清空") }
                    }
                }
                if (loading) {
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                } else {
                    LazyColumn(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(max = 320.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        items(visibleApps, key = { it.packageName }) { item ->
                            val isChecked = item.packageName in selected
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        selected = if (isChecked) selected - item.packageName else selected + item.packageName
                                    }
                                    .padding(vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Checkbox(
                                    checked = isChecked,
                                    onCheckedChange = { checked ->
                                        selected = if (checked) selected + item.packageName else selected - item.packageName
                                    },
                                )
                                Column(Modifier.weight(1f)) {
                                    Text(item.label, style = MaterialTheme.typography.bodyMedium)
                                    Text(
                                        "${item.packageName} · UID ${item.uid}",
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(onClick = { onConfirm(selected) }) { Text("确认应用") }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消") }
        },
    )
}
