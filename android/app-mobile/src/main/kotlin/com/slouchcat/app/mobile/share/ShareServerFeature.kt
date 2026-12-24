package com.slouchcat.app.mobile.share

import android.content.ClipData
import android.content.ClipboardManager
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import com.slouchcat.app.mobile.AppGraph
import com.slouchcat.app.mobile.shell.AppScope
import com.slouchcat.app.mobile.shell.Feature
import com.slouchcat.app.mobile.shell.MoreEntry
import com.slouchcat.app.mobile.shell.MoreSection
import com.slouchcat.core.design.SlouchcatIcon
import com.slouchcat.core.session.ServerRepository
import com.slouchcat.core.strings.R
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

@Serializable
data object ShareServerRoute

/** «Mehr › Server teilen» (concept 35, 4.1), for every signed-in profile. */
class ShareServerFeature(
    /** The server's own operations; tests bring their own. */
    private val server: (AppGraph) -> ServerRepository = { it.serverRepository },
) : Feature {
    override val more = listOf(
        MoreEntry("share", MoreSection.Server, 10, R.string.app_share_title, SlouchcatIcon.Qr, ShareServerRoute, subtitle = { stringResource(R.string.app_share_moreHint) }),
    )

    override fun NavGraphBuilder.register(app: AppScope) {
        composable<ShareServerRoute> {
            val vm = viewModel { ShareServerViewModel(app.graph.session, server(app.graph)) }
            val state by vm.state.collectAsStateWithLifecycle()
            val snackbar = remember { SnackbarHostState() }
            val scope = rememberCoroutineScope()
            val message = remember { mutableStateOf<Job?>(null) }
            val context = LocalContext.current
            val label = stringResource(R.string.app_setup_addressLabel)
            val copied = stringResource(R.string.app_share_copied)
            ShareServerScreen(
                state = state,
                snackbar = snackbar,
                onBack = app.navigator::back,
                onRetry = vm::load,
                onLocalOnly = vm::onLocalOnly,
                onCopy = { address ->
                    context.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText(label, address))
                    // Repeated taps show one message, not one after the other.
                    message.value?.cancel()
                    message.value = scope.launch { snackbar.showSnackbar(copied) }
                },
            )
        }
    }
}
