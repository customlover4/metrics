package handlers

import (
	"errors"
	"fmt"
	"net/http"
	urlParser "net/url"
	"runtime"
	"shortener/internal/entities/redirect"
	"shortener/internal/entities/request"
	"shortener/internal/entities/response"
	"shortener/internal/entities/url"
	"shortener/internal/service"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wb-go/wbf/ginext"
	"github.com/wb-go/wbf/zlog"
)

type servicer interface {
	// for urls
	CreateURL(u url.URL) (string, error)
	URL(alias string) (string, error)

	// for redirects
	CreateRedirect(redirects redirect.Redirect)
	Redirects(alias string) ([]redirect.Redirect, error)
	AgrigatedRedirects(opts redirect.AgrigateOpts) (redirect.Agrigated, error)
}

func MainHandler() gin.HandlerFunc {
	return func(ctx *ginext.Context) {
		ctx.HTML(200, "main.html", nil)
	}
}

func NewShort(s servicer) gin.HandlerFunc {
	return func(ctx *ginext.Context) {
		const op = "internal.handlers.newShort"

		var ns request.NewShort
		if err := ctx.BindJSON(&ns); err != nil {
			ctx.JSONP(http.StatusBadRequest, response.Error(
				"wrong json values (type)",
			))
			return
		}
		short, msg := ns.Validate()
		if msg != "" {
			ctx.JSONP(http.StatusBadRequest, response.Error(
				msg,
			))
			return
		}

		alias, err := s.CreateURL(short)
		if errors.Is(err, service.ErrNotValidData) {
			ctx.JSONP(http.StatusServiceUnavailable, response.Error(
				"url format: http://example.com",
			))
			return
		} else if errors.Is(err, service.ErrNotUnique) {
			ctx.JSONP(http.StatusServiceUnavailable, response.Error(
				"not unique alias",
			))
			return
		} else if err != nil {
			zlog.Logger.Error().Err(err).Msg("op: " + op)
			ctx.JSONP(http.StatusInternalServerError, response.Error(
				"internal server error on our service",
			))
			return
		}

		ctx.JSONP(http.StatusOK, response.OK(alias))
	}
}

func Redirect(s servicer) gin.HandlerFunc {
	return func(ctx *ginext.Context) {
		const op = "internal.handlers.Redirect"

		alias := ctx.Param("short_url")
		original, err := s.URL(alias)
		if errors.Is(err, service.ErrNotValidData) {
			ctx.JSONP(http.StatusServiceUnavailable, response.Error(
				"not valid data for redirecting",
			))
			return
		} else if errors.Is(err, service.ErrNotFound) {
			ctx.JSONP(http.StatusNotFound, response.Error(
				"not found link",
			))
			return
		} else if err != nil {
			zlog.Logger.Error().Err(err).Msg("op: " + op)
			ctx.JSONP(http.StatusInternalServerError, response.Error(
				"internal server error on our service",
			))
			return
		}

		go s.CreateRedirect(redirect.Redirect{
			Alias:     alias,
			Date:      time.Now().UTC(),
			UserAgent: ctx.Request.UserAgent(),
		})

		url, err := urlParser.Parse(original)
		if err != nil {
			zlog.Logger.Error().Err(err).Msg("op: " + op)
			ctx.JSONP(http.StatusInternalServerError, response.Error(
				"internal server error on our service",
			))
			return
		}
		if url.Scheme == "" {
			url.Scheme = "https"
		}

		ctx.Redirect(http.StatusTemporaryRedirect, url.String())
	}
}

func Analytics(s servicer) gin.HandlerFunc {
	return func(ctx *ginext.Context) {
		const op = "internal.handlers.Redirects"
		var opts redirect.AgrigateOpts
		if err := ctx.ShouldBindQuery(&opts); err != nil {
			ctx.HTML(http.StatusBadRequest, "400.html", struct{ Msg string }{err.Error()})
			return
		}

		alias := ctx.Param("short_url")
		opts.Alias = alias

		redirects, err := s.AgrigatedRedirects(opts)
		if errors.Is(err, service.ErrNotFound) {
			ctx.HTML(http.StatusNotFound, "404.html", nil)
			return
		} else if errors.Is(err, service.ErrNotValidData) {
			ctx.HTML(http.StatusServiceUnavailable, "400.html", struct{ Msg string }{err.Error()})
			return
		} else if err != nil {
			zlog.Logger.Error().Err(err).Msg("op: " + op)
			ctx.HTML(http.StatusInternalServerError, "500.html", nil)
			return
		}

		if opts.Page == 0 {
			opts.Page++
		}
		ctx.HTML(http.StatusOK, "redirects.html", gin.H{
			"Aggregated": redirects,
			"Opts":       opts,
		})
	}
}

func Metrics() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Header("Content-Type", "text/plain")

		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)

		w := ctx.Writer

		// --- Основные метрики ---
		fmt.Fprintf(w, "# HELP go_alloc_bytes Байты выделенные и используемые в данный момент.\n")
		fmt.Fprintf(w, "# TYPE go_alloc_bytes gauge\n")
		fmt.Fprintf(w, "go_alloc_bytes %d\n\n", ms.Alloc)

		fmt.Fprintf(w, "# HELP go_total_alloc_bytes_total Выделенная память за все время.\n")
		fmt.Fprintf(w, "# TYPE go_total_alloc_bytes_total counter\n")
		fmt.Fprintf(w, "go_total_alloc_bytes_total %d\n\n", ms.TotalAlloc)

		fmt.Fprintf(w, "# HELP go_num_gc_total Количество запусков GC.\n")
		fmt.Fprintf(w, "# TYPE go_num_gc_total counter\n")
		fmt.Fprintf(w, "go_num_gc_total %d\n\n", ms.NumGC)

		fmt.Fprintf(w, "# HELP go_heap_objects Количество живых объектов в куче.\n")
		fmt.Fprintf(w, "# TYPE go_heap_objects gauge\n")
		fmt.Fprintf(w, "go_heap_objects %d\n\n", ms.HeapObjects)

		fmt.Fprintf(w, "# HELP go_next_gc_bytes Порог аллокаций для запуска GC.\n")
		fmt.Fprintf(w, "# TYPE go_next_gc_bytes gauge\n")
		fmt.Fprintf(w, "go_next_gc_bytes %d\n\n", ms.NextGC)

		fmt.Fprintf(w, "# HELP go_gc_pause_total_ns Общее время потраченное на паузы GC.\n")
		fmt.Fprintf(w, "# TYPE go_gc_pause_total_ns counter\n")
		fmt.Fprintf(w, "go_gc_pause_total_ns %d\n\n", ms.PauseTotalNs)

		fmt.Fprintf(w, "# HELP go_gc_cpu_fraction Доля процессора потраченная на GC.\n")
		fmt.Fprintf(w, "# TYPE go_gc_cpu_fraction gauge\n")
		fmt.Fprintf(w, "go_gc_cpu_fraction %f\n\n", ms.GCCPUFraction)

		// Последнее время GC (в Unix timestamp)
		var lastGCSeconds float64 = 0
		if ms.LastGC != 0 {
			// ms.LastGC — наносекунды с эпохи
			lastGCSeconds = float64(ms.LastGC) / 1e9
		}
		fmt.Fprintf(w, "# HELP go_last_gc_time_seconds Время последнего GC (timestamp).\n")
		fmt.Fprintf(w, "# TYPE go_last_gc_time_seconds gauge\n")
		fmt.Fprintf(w, "go_last_gc_time_seconds %f\n\n", lastGCSeconds)
	}
}
