package httpapi

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
)

type agentRole struct {
	key       api.AgentKey
	usesModel bool
	tasks     []string
}

var agentRoster = []agentRole{
	{key: api.AgentScout},
	{key: api.AgentReader},
	{key: api.AgentAnalyst, usesModel: true, tasks: []string{"extract_facts"}},
	{key: api.AgentChecker},
	{key: api.AgentArchivist, usesModel: true, tasks: []string{"extract_company_facts", "evidence_fit"}},
	{key: api.AgentAssistant, usesModel: true, tasks: []string{chatTask, "chat_summary"}},
}

func agentForTask(task string) (api.AgentKey, bool) {
	for _, a := range agentRoster {
		for _, t := range a.tasks {
			if t == task {
				return a.key, true
			}
		}
	}
	return "", false
}

func agentForJob(isDocument bool, stage string) api.AgentKey {
	switch {
	case isDocument, stage == "stage.match":
		return api.AgentArchivist
	case stage == "stage.extract":
		return api.AgentAnalyst
	default:
		return api.AgentReader
	}
}

func (s *Server) GetAgentOverview(w http.ResponseWriter, r *http.Request) {
	out := api.AgentOverview{Queue: []api.AgentQueueItem{}}
	ctx := r.Context()
	monthly := map[api.AgentKey]struct {
		cents float64
		calls int
	}{}
	err := s.tenant(r, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT j.id, j.state, j.stage, j.done, j.total, j.attempts, j.created_at, j.tender_id, j.document_id,
				coalesce(d.filename, n.title, '')
			FROM pipeline_jobs j
			LEFT JOIN documents d ON d.id = j.document_id
			LEFT JOIN tenders t ON t.id = j.tender_id AND j.document_id IS NULL
			LEFT JOIN notices n ON n.id = t.notice_id
			WHERE j.state IN ('queued', 'running')
			ORDER BY j.state = 'running' DESC, j.created_at`)
		if err != nil {
			return err
		}
		out.Queue, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (api.AgentQueueItem, error) {
			var q api.AgentQueueItem
			err := row.Scan(&q.JobId, &q.State, &q.Stage, &q.Done, &q.Total, &q.Attempts, &q.QueuedAt, &q.TenderId, &q.DocumentId, &q.Subject)
			q.Agent = agentForJob(q.DocumentId != nil, q.Stage)
			if q.DocumentId != nil {
				q.TenderId = nil
			}
			return q, err
		})
		if err != nil {
			return err
		}

		rows, err = tx.Query(ctx, `SELECT task, count(*), sum(cost_cents) FROM usage_events
			WHERE at >= date_trunc('month', now()) GROUP BY task`)
		if err != nil {
			return err
		}
		var task string
		var calls int
		var cents float64
		_, err = pgx.ForEachRow(rows, []any{&task, &calls, &cents}, func() error {
			if key, ok := agentForTask(task); ok {
				m := monthly[key]
				m.cents += cents
				m.calls += calls
				monthly[key] = m
			}
			out.Cost.MonthCents += cents
			return nil
		})
		if err != nil {
			return err
		}

		return tx.QueryRow(ctx, `SELECT t.budget_cents,
				coalesce((SELECT sum(cost_cents) FROM usage_events), 0),
				coalesce((SELECT sum(cost_cents) FROM usage_events WHERE at >= date_trunc('day', now())), 0),
				(SELECT count(DISTINCT tender_id) FROM usage_events WHERE tender_id IS NOT NULL AND at >= date_trunc('month', now()))
			FROM tenants t WHERE t.id = $1`, principal(r).TenantID).
			Scan(&out.Cost.BudgetCents, &out.Cost.UsedCents, &out.Cost.TodayCents, &out.Cost.TendersThisMonth)
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, a := range agentRoster {
		sum := api.AgentSummary{Key: a.key, UsesModel: a.usesModel, MonthCents: monthly[a.key].cents, MonthCalls: monthly[a.key].calls}
		for _, q := range out.Queue {
			if q.Agent != a.key {
				continue
			}
			if q.State == api.AgentQueueItemStateRunning {
				sum.Running++
			} else {
				sum.Queued++
			}
		}
		out.Agents = append(out.Agents, sum)
	}
	writeJSON(w, http.StatusOK, out)
}
