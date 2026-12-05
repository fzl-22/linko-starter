package middleware

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var defaultHTTPRequestsTotal = promauto.NewCounterVec(
	prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total number of HTTP requests.",
	},
	[]string{"method", "path", "status"},
)

func Metrics(counter *prometheus.CounterVec) fiber.Handler {
	if counter == nil {
		counter = defaultHTTPRequestsTotal
	}

	return func(c fiber.Ctx) error {
		err := c.Next()

		method := strings.Clone(c.Method())
		path := strings.Clone(c.Path())
		status := strconv.Itoa(c.Response().StatusCode())

		counter.WithLabelValues(method, path, status).Inc()
		return err
	}
}
