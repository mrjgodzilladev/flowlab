package storage

import (
	"encoding/json"

	"flowlab/internal/domain"
)

func (s Store) EnableWebhook(workflow domain.Workflow, digest [32]byte) error {
	body, err := json.Marshal(workflow)
	if err != nil {
		return err
	}
	result, err := s.Exec(`
		INSERT INTO webhooks(workflow,digest,snapshot)
		SELECT id,?,? FROM workflows WHERE id=? AND revision=?
			AND COALESCE(json_extract(body,'$.archived'),0)=0
		ON CONFLICT(workflow) DO UPDATE SET digest=excluded.digest,snapshot=excluded.snapshot
	`, digest[:], body, workflow.ID, workflow.Revision)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return Conflict
	}
	return err
}

func (s Store) Webhook(id string) (version domain.WorkflowVersion, digest []byte, err error) {
	var body []byte
	err = s.QueryRow("SELECT digest,snapshot FROM webhooks WHERE workflow=?", id).Scan(&digest, &body)
	if err == nil {
		err = json.Unmarshal(body, &version)
	}
	return
}
