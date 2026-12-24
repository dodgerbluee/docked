package graph

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/dockedapp/backend/graph/model"
	"github.com/dockedapp/backend/internal/db"
	"github.com/dockedapp/backend/internal/intents"
)

func (r *Resolver) appPolicyJSON(ctx context.Context, uid int64, policy model.JSON, kind, cron string, filters ...[]string) (string, error) {
	for _, filter := range filters {
		if filter != nil {
			return "", errors.New("app intents cannot include container filters")
		}
	}
	data, err := json.Marshal(policy)
	if err != nil {
		return "", err
	}
	p, err := intents.ParseAppPolicy(string(data))
	if err != nil {
		return "", err
	}
	if err = p.ValidateSchedule(kind, cron); err != nil {
		return "", err
	}
	for _, id := range p.RunnerIDs {
		runner, err := db.GetRunnerByID(ctx, r.DB, id, uid)
		if err != nil || runner == nil || !runner.Enabled {
			return "", errors.New("choose an available runner")
		}
	}
	return string(data), nil
}

func (r *Resolver) previewApps(ctx context.Context, uid int64, raw string) (model.JSON, error) {
	p, err := intents.ParseAppPolicy(raw)
	if err != nil {
		return nil, err
	}
	report, err := intents.PreviewApps(ctx, r.DB, uid, p)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	var result model.JSON
	err = json.Unmarshal(data, &result)
	return result, err
}
