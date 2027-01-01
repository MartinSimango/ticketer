package handler

import (
	"net/http"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// ListQuestions handles GET /api/v1/questions.
func (h *Handler) ListQuestions(w http.ResponseWriter, r *http.Request, params api.ListQuestionsParams) {
	out, err := h.svc.Questions.List(r.Context(), deref(params.Project), deref(params.Ticket), params.All != nil && *params.All)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// AnswerQuestions handles POST /api/v1/tickets/{id}/answers.
func (h *Handler) AnswerQuestions(w http.ResponseWriter, r *http.Request, id string) {
	var in api.Answers
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Questions.Answer(r.Context(), id, in.Answers)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// ApproveSpec handles POST /api/v1/tickets/{id}/spec/approve.
func (h *Handler) ApproveSpec(w http.ResponseWriter, r *http.Request, id string) {
	var in api.SpecApprove
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Questions.Approve(r.Context(), id, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}

// RejectSpec handles POST /api/v1/tickets/{id}/spec/reject.
func (h *Handler) RejectSpec(w http.ResponseWriter, r *http.Request, id string) {
	var in api.SpecReject
	if err := decode(r, &in); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	out, err := h.svc.Questions.Reject(r.Context(), id, in)
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	h.write(w, http.StatusOK, out)
}
