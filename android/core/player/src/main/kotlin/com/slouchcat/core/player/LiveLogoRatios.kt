package com.slouchcat.core.player

/**
 * The proportion (width / height) of the channel logos seen in this process, by the model the
 * image loader got for them: a logo seen once takes its own width at once when it comes back on a
 * change of channel, instead of starting square and moving the line when it has loaded. Bounded:
 * the [capacity] logos used last stay.
 */
class LiveLogoRatios(private val capacity: Int = CAPACITY) {
    private val ratios = object : LinkedHashMap<Any, Float>(INITIAL, LOAD, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<Any, Float>?) = size > capacity
    }

    @Synchronized
    fun get(model: Any): Float? = ratios[model]

    @Synchronized
    fun put(model: Any, ratio: Float) {
        ratios[model] = ratio
    }

    /** Forgets every proportion: a test starts from logos never seen. */
    @Synchronized
    fun clear() {
        ratios.clear()
    }

    companion object {
        /** More than the channels of a full list of a big source shown in one evening. */
        const val CAPACITY = 256
        private const val INITIAL = 16
        private const val LOAD = 0.75f

        /** The one of the process, shared by the screens of an app. */
        val shared = LiveLogoRatios()
    }
}
