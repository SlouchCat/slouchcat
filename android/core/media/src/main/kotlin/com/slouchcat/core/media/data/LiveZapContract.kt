package com.slouchcat.core.media.data

import com.slouchcat.core.api.generated.models.LiveZapList as ContractZapList

/**
 * The zap list as the server names it for its preload (contract 1.50.0, `LiveZapList`, `05` 6): all
 * channels by number, a group or the favourites. The server knows no other list, so a list it
 * cannot name is the closest one it knows: «Zuletzt gesehen» is all channels (`null`, the
 * contract's default), a filtered list with «Meine Sender» the favourites, one with a group that
 * group, any other filter all channels. The client only names the list; the server chooses
 * (rule 12).
 */
fun LiveZapList.contract(): ContractZapList? = when (this) {
    LiveZapList.All -> ContractZapList(kind = ContractZapList.Kind.ALL)
    LiveZapList.Favorites -> ContractZapList(kind = ContractZapList.Kind.FAVORITES)
    is LiveZapList.Group -> ContractZapList(kind = ContractZapList.Kind.GROUP, groupId = id)
    LiveZapList.Recent -> null
    is LiveZapList.Filtered -> {
        val group = query.group
        when {
            query.favorites -> ContractZapList(kind = ContractZapList.Kind.FAVORITES)
            group != null -> ContractZapList(kind = ContractZapList.Kind.GROUP, groupId = group)
            else -> ContractZapList(kind = ContractZapList.Kind.ALL)
        }
    }
}
