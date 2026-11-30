package com.slouchcat.core.media.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import com.slouchcat.core.api.generated.models.LiveZapList as ContractZapList

/** The zap lists of the apps as the server names them for its preload (contract 1.50.0, `05` 6). */
class LiveZapContractTest {
    @Test
    fun theListsTheServerKnowsAreNamedAsThey() {
        assertEquals(ContractZapList(ContractZapList.Kind.ALL), LiveZapList.All.contract())
        assertEquals(ContractZapList(ContractZapList.Kind.FAVORITES), LiveZapList.Favorites.contract())
        assertEquals(ContractZapList(ContractZapList.Kind.GROUP, groupId = 7), LiveZapList.Group(7, "Testgruppe Nord").contract())
    }

    @Test
    fun anotherListIsTheClosestTheServerKnows() {
        // «Zuletzt gesehen»: not named, the server takes all channels by number.
        assertNull(LiveZapList.Recent.contract())
        assertEquals(ContractZapList(ContractZapList.Kind.FAVORITES), LiveZapList.Filtered(LiveQuery(text = "Test", favorites = true)).contract())
        assertEquals(ContractZapList(ContractZapList.Kind.GROUP, groupId = 9), LiveZapList.Filtered(LiveQuery(country = "CH", group = 9), "Testgruppe Süd").contract())
        assertEquals(ContractZapList(ContractZapList.Kind.ALL), LiveZapList.Filtered(LiveQuery(language = "de")).contract())
    }
}
