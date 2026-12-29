package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// ListWebhooks handles GET /api/v1/webhooks.
func (h *Handler) ListWebhooks(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Webhooks.List(r.Context())
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// CreateWebhook handles POST /api/v1/webhooks.
func (h *Handler) CreateWebhook(w http.ResponseWriter, r *http.Request) {
	var in api.WebhookCreate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Webhooks.Create(r.Context(), in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusCreated, out)
}

// GetWebhook handles GET /api/v1/webhooks/{id}.
func (h *Handler) GetWebhook(w http.ResponseWriter, r *http.Request, id api.WebhookID) {
	out, err := h.svc.Webhooks.Get(r.Context(), id)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// UpdateWebhook handles PATCH /api/v1/webhooks/{id}.
func (h *Handler) UpdateWebhook(w http.ResponseWriter, r *http.Request, id api.WebhookID) {
	var in api.WebhookUpdate
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Webhooks.Update(r.Context(), id, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// DeleteWebhook handles DELETE /api/v1/webhooks/{id}.
func (h *Handler) DeleteWebhook(w http.ResponseWriter, r *http.Request, id api.WebhookID) {
	if err := h.svc.Webhooks.Delete(r.Context(), id); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TestWebhook handles POST /api/v1/webhooks/{id}/test.
func (h *Handler) TestWebhook(w http.ResponseWriter, r *http.Request, id api.WebhookID) {
	out, err := h.svc.Webhooks.Test(r.Context(), id)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ListWebhookDeliveries handles GET /api/v1/webhooks/{id}/deliveries.
func (h *Handler) ListWebhookDeliveries(w http.ResponseWriter, r *http.Request, id api.WebhookID, params api.ListWebhookDeliveriesParams) {
	filter := service.DeliveryFilter{Before: deref(params.Before), Limit: params.Limit}
	if params.Status != nil {
		filter.Status = *params.Status
	}
	out, err := h.svc.Webhooks.Deliveries(r.Context(), id, filter)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// RedeliverWebhookDelivery handles
// POST /api/v1/webhooks/{id}/deliveries/{delivery}/redeliver.
func (h *Handler) RedeliverWebhookDelivery(w http.ResponseWriter, r *http.Request, id api.WebhookID, delivery string) {
	out, err := h.svc.Webhooks.Redeliver(r.Context(), id, delivery)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusAccepted, out)
}
