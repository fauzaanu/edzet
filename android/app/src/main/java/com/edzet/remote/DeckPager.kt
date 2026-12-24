package com.edzet.remote

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import android.util.LruCache
import android.view.Gravity
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.ImageView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.PagerSnapHelper
import androidx.recyclerview.widget.RecyclerView
import java.util.concurrent.Executors

/** One serial PDF renderer for both the large slides and the thumbnail strip. */
internal class DeckPager(
    context: Context, descriptor: ParcelFileDescriptor? = null,
    private var count: Int = 0, private val first: ByteArray? = null,
    private val cached: (Int) -> ByteArray? = { null },
    private val fetch: ((Int, (ByteArray?) -> Unit) -> Long)? = null,
    private val cancel: (Long) -> Unit = {},
    private val ready: () -> Unit, private val failed: () -> Unit,
) : StudioUi(context) {
    private val worker = Executors.newSingleThreadExecutor()
    private var renderer: PdfRenderer? = null
    private var closed = false
    private val requests = mutableMapOf<Int, Long>()
    private val waiting = mutableMapOf<Int, MutableList<(ByteArray?) -> Unit>>()
    private val images = object : LruCache<Pair<Int, Boolean>, Bitmap>(24 shl 20) {
        override fun sizeOf(key: Pair<Int, Boolean>, value: Bitmap) = value.byteCount
    }
    private val pages = RecyclerView(ctx)
    private val strip = RecyclerView(ctx)
    private val snap = PagerSnapHelper()
    private var index = 0
    private val counter = text("", TypeScale.TitleMedium)
    private var zoom = 1f
    private var panX = 0f
    private var panY = 0f
    private var lastX = 0f
    private var lastY = 0f

    private fun transform(scale: Float) {
        val slide = pages.findViewHolderForAdapterPosition(index)?.itemView ?: return
        zoom = scale.coerceIn(1f, 4f)
        val dx = slide.width * (zoom - 1) / 2
        val dy = slide.height * (zoom - 1) / 2
        panX = panX.coerceIn(-dx, dx)
        panY = panY.coerceIn(-dy, dy)
        slide.scaleX = zoom
        slide.scaleY = zoom
        slide.translationX = panX
        slide.translationY = panY
    }
    private val pinch = ScaleGestureDetector(ctx, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScale(detector: ScaleGestureDetector): Boolean {
            transform(zoom * detector.scaleFactor)
            return true
        }
    })
    private fun selected(position: Int) {
        if (position !in 0 until count) return
        transform(1f)
        val previous = index
        index = position
        counter.text = "Slide ${index + 1} of $count"
        strip.adapter?.notifyItemChanged(previous)
        strip.adapter?.notifyItemChanged(index)
        strip.scrollToPosition(index)
    }
    private fun show(position: Int) {
        if (position !in 0 until count) return
        selected(position)
        pages.scrollToPosition(position)
    }
    private class Slide(val box: FrameLayout) : RecyclerView.ViewHolder(box)
    private inner class Slides(val small: Boolean) : RecyclerView.Adapter<Slide>() {
        override fun getItemCount() = count
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) = Slide(FrameLayout(ctx).apply {
            layoutParams = RecyclerView.LayoutParams(if (small) dp(100) else FULL, FULL)
            setPadding(dp(5), dp(5), dp(5), dp(5))
        })
        override fun onBindViewHolder(holder: Slide, position: Int) {
            val box = holder.box
            box.removeAllViews()
            box.isSelected = small && position == index
            box.background = if (box.isSelected) surface(p.accentTint, 8, p.accent) else null
            box.contentDescription = "Slide ${position + 1}"
            if (small) box.setOnClickListener { show(position) }
            val image = ImageView(ctx).apply { scaleType = ImageView.ScaleType.FIT_CENTER }
            box.addView(image, FULL, FULL)
            val key = position to small
            images.get(key)?.let { image.setImageBitmap(it); return }
            fun paint(data: ByteArray?) {
                if (closed || image.parent !== box) return
                worker.execute {
                    val bitmap = runCatching {
                        if (data != null) memoryPdf(ctx, data).use { fd ->
                            PdfRenderer(fd).use { render(it, 0, small) }
                        } else render(checkNotNull(renderer), position, small)
                    }.getOrNull()
                    pages.post {
                        if (closed || image.parent !== box) return@post
                        if (bitmap == null) {
                            box.addView(button("Retry", R.drawable.ic_refresh, ButtonKind.Secondary) {
                                notifyItemChanged(position)
                            }, FrameLayout.LayoutParams(WRAP, WRAP, Gravity.CENTER))
                        } else {
                            images.put(key, bitmap)
                            image.setImageBitmap(bitmap)
                        }
                    }
                }
            }
            val data = if (position == 0) first else cached(position)
            if (fetch == null || data != null) paint(data)
            else {
                val callbacks = waiting.getOrPut(position) { mutableListOf() }
                callbacks.add(::paint)
                if (callbacks.size == 1) requests[position] = fetch.invoke(position) { bytes ->
                    requests.remove(position)
                    waiting.remove(position)?.forEach { it(bytes) }
                }
            }
        }
    }

    private fun render(pdf: PdfRenderer, index: Int, small: Boolean) = pdf.openPage(index).use { page ->
        val scale = (if (small) 260f else 1920f) / maxOf(page.width, page.height)
        Bitmap.createBitmap((page.width * scale).toInt().coerceAtLeast(1),
            (page.height * scale).toInt().coerceAtLeast(1), Bitmap.Config.ARGB_8888).apply {
            eraseColor(Color.WHITE)
            page.render(this, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
        }
    }

    val view = object : android.widget.LinearLayout(ctx) {
        override fun onDetachedFromWindow() {
            closed = true
            requests.values.toList().forEach(cancel)
            waiting.clear()
            worker.execute { renderer?.close() }
            worker.shutdown()
            images.evictAll()
            super.onDetachedFromWindow()
        }
    }.apply {
        orientation = android.widget.LinearLayout.VERTICAL
        setBackgroundColor(p.frame)
        fill(pages)
        addView(strip, FULL, dp(68))
        addView(row().apply {
            setBackgroundColor(p.chrome)
            addView(workspaceTool(R.drawable.ic_back, "Previous slide") { show(index - 1) })
            fill(counter)
            addView(button("Fit", 0, ButtonKind.Quiet) { transform(1f) })
            addView(workspaceTool(R.drawable.ic_back, "Next slide") { show(index + 1) }.apply { scaleX = -1f })
        }, FULL, WRAP)
    }

    init {
        pages.layoutManager = LinearLayoutManager(ctx, RecyclerView.HORIZONTAL, false)
        strip.layoutManager = LinearLayoutManager(ctx, RecyclerView.HORIZONTAL, false)
        strip.itemAnimator = null
        snap.attachToRecyclerView(pages)
        pages.addOnScrollListener(object : RecyclerView.OnScrollListener() {
            override fun onScrollStateChanged(view: RecyclerView, state: Int) {
                if (state == RecyclerView.SCROLL_STATE_IDLE) {
                    val slide = snap.findSnapView(view.layoutManager) ?: return
                    selected(view.getChildAdapterPosition(slide))
                }
            }
        })
        pages.addOnItemTouchListener(object : RecyclerView.SimpleOnItemTouchListener() {
            override fun onInterceptTouchEvent(rv: RecyclerView, e: MotionEvent): Boolean {
                lastX = e.x
                lastY = e.y
                pinch.onTouchEvent(e)
                return e.pointerCount > 1 || zoom > 1f
            }
            override fun onTouchEvent(rv: RecyclerView, e: MotionEvent) {
                pinch.onTouchEvent(e)
                if (e.pointerCount == 1 && e.actionMasked == MotionEvent.ACTION_MOVE) {
                    panX += e.x - lastX
                    panY += e.y - lastY
                    transform(zoom)
                }
                lastX = e.x
                lastY = e.y
            }
        })
        fun mount() {
            if (closed) return
            if (count !in 1..500) return failed()
            pages.adapter = Slides(false)
            strip.adapter = Slides(true)
            selected(0)
            ready()
        }
        if (descriptor == null) mount() else worker.execute {
            renderer = runCatching { PdfRenderer(descriptor) }.getOrNull()
            if (renderer == null) descriptor.close()
            val size = renderer?.pageCount ?: 0
            pages.post { count = size; mount() }
        }
    }
}
