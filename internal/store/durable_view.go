package store

import (
	"context"
	"fmt"
)

// AddDurableViewMessage projects a journal-owned message. Reapplying an
// identical projection is harmless; a reused ID with different content fails.
func (s *Store) AddDurableViewMessage(ctx context.Context, id, sessionID, role, content string, payload map[string]any) (bool, error) {
	return s.addDurableViewMessage(ctx, id, sessionID, role, content, payload, "", nil)
}

// AddDurableViewReply projects the last provider request's occupancy together
// with the journal-owned reply. Replays neither duplicate nor refresh the measurement.
func (s *Store) AddDurableViewReply(ctx context.Context, id, sessionID, turnID, content string, payload, measurement map[string]any) (bool, error) {
	return s.addDurableViewMessage(ctx, id, sessionID, "assistant", content, payload, turnID, measurement)
}

func (s *Store) addDurableViewMessage(ctx context.Context, id, sessionID, role, content string, payload map[string]any, turnID string, measurement map[string]any) (bool, error) {
	raw, err := marshalJSON(payload)
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `insert into messages (id, session_id, role, content, payload_json, created_at)
		values (?, ?, ?, ?, ?, `+defaultNow+`) on conflict(id) do nothing`, id, sessionID, role, content, raw)
	if err != nil {
		return false, err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if inserted == 0 {
		var existingSession, existingRole, existingContent string
		if err := tx.QueryRowContext(ctx, `select session_id, role, content from messages where id = ?`, id).
			Scan(&existingSession, &existingRole, &existingContent); err != nil {
			return false, err
		}
		if existingSession != sessionID || existingRole != role || existingContent != content {
			return false, fmt.Errorf("durable message projection conflicts with %q", id)
		}
		return false, nil
	}
	if measurement != nil {
		measured, err := marshalJSON(measurement)
		if err != nil {
			return false, err
		}
		result, err := tx.ExecContext(ctx, `insert into turn_events (turn_id, session_id, seq, event_type, payload_json, created_at)
			select t.id, t.session_id, coalesce((select max(seq)+1 from turn_events where turn_id=t.id),1),
			'context.measured', ?, `+defaultNow+` from turns t where t.id=? and t.session_id=?`, measured, turnID, sessionID)
		if err != nil {
			return false, err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return false, fmt.Errorf("durable reply %q has no matching session turn", id)
		}
	}
	if _, err := tx.ExecContext(ctx, `update sessions set updated_at = `+defaultNow+` where id = ?`, sessionID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ReopenDurableView prepares the disposable application queue for reattachment.
// This must only run at startup while the matching durable journal is held
// exclusively, before other code can use this projection. No legacy checkpoint
// events are interpreted here. Durable submission keys are the original turn IDs.
func (s *Store) ReopenDurableView(ctx context.Context) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `update turns set
		metadata_json = case when status = 'cancelling' then json_set(metadata_json, '$.durable_resume_cancel', json('true')) else metadata_json end,
		status = 'queued', phase = 'queued', queue_position = 0
		where status in ('running', 'waiting_on_tools', 'cancelling')`); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `delete from session_active_turns`); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `select distinct session_id from turns where status = 'queued' order by session_id`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return ids, tx.Commit()
}

// NextDurableSteering reads without claiming; only durable admission may
// acknowledge the view row. This leaves an input available after a crash.
func (s *Store) NextDurableSteering(ctx context.Context, sessionID, turnID string) (SteeringMessage, error) {
	var input SteeringMessage
	var payload, media string
	err := s.db.QueryRowContext(ctx, `select id, role, content, payload_json, media_json, coalesce(source_queue_id,'')
		from steering_queue where session_id = ? and status = 'queued'
		and (source_queue_id is null or turn_id = ?)
		order by id limit 1`, sessionID, turnID).
		Scan(&input.ID, &input.Role, &input.Content, &payload, &media, &input.SourceQueueID)
	if err != nil {
		return input, err
	}
	input.Payload, err = unmarshalJSONMap(payload)
	if err == nil {
		input.Media, err = unmarshalJSONStringArray(media)
	}
	return input, err
}

// ConfirmDurableSteering projects native admission in one transaction.
func (s *Store) ConfirmDurableSteering(ctx context.Context, sessionID, turnID string, input SteeringMessage, payload map[string]any) error {
	raw, err := marshalJSON(payload)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `update steering_queue set status='dequeued', turn_id=?, updated_at=`+defaultNow+`
		where id=? and session_id=? and status='queued' and (source_queue_id is null or turn_id=?)`, turnID, input.ID, sessionID, turnID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	id := fmt.Sprintf("durable-steering-%d", input.ID)
	if _, err := tx.ExecContext(ctx, `insert into messages(id,session_id,role,content,payload_json,created_at)
		values(?,?,?,?,?,`+defaultNow+`)`, id, sessionID, input.Role, input.Content, raw); err != nil {
		return err
	}
	if input.SourceQueueID != "" {
		if _, err := tx.ExecContext(ctx, `update turns set status='cancelled',phase='steered',finished_at=`+defaultNow+`,updated_at=`+defaultNow+`
			where id=? and session_id=? and status='steering'`, input.SourceQueueID, sessionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LinkDurableUserEntry records the journal entry for a projected user prompt.
// This lets /fork address the authoritative transcript after a restart.
func (s *Store) LinkDurableUserEntry(ctx context.Context, sessionID, turnID, entry string) error {
	_, err := s.db.ExecContext(ctx, `update messages
		set payload_json=json_set(payload_json, '$.durable_entry', ?)
		where session_id=? and role='user' and json_extract(payload_json,'$.turn_id')=?
		and coalesce(json_extract(payload_json,'$.steering'),0)=0`, entry, sessionID, turnID)
	return err
}

// LinkDurableViewEntries attaches journal entry IDs to explicitly imported
// messages. Only the matching view session can be updated.
func (s *Store) LinkDurableViewEntries(ctx context.Context, sessionID string, links map[string]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for message, entry := range links {
		if _, err := tx.ExecContext(ctx, `update messages set payload_json=json_set(payload_json, '$.durable_entry', ?) where session_id=? and id=?`, entry, sessionID, message); err != nil {
			return err
		}
	}
	return tx.Commit()
}
