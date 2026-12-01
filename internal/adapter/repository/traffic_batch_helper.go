package repository

import (
	"strings"
	"time"

	"panel/internal/domain"

	"gorm.io/gorm"
)

const trafficUpdateBatchSize = 200

type trafficDeltaRow struct {
	key  string
	up   int64
	down int64
}

// batchIncrementTraffic 使用 CASE ... WHEN ... WHERE ... IN (...) 分批原子累加流量计数器，将逐条 UPDATE 合并为分批更新。
func batchIncrementTraffic(
	tx *gorm.DB,
	table string,
	keyCol string,
	rows []trafficDeltaRow,
	now time.Time,
	extraWhere string,
	extraArgs ...interface{},
) error {
	for start := 0; start < len(rows); start += trafficUpdateBatchSize {
		end := start + trafficUpdateBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[start:end]

		var upCase, downCase strings.Builder
		upCase.WriteString("up_bytes + CASE " + keyCol)
		downCase.WriteString("down_bytes + CASE " + keyCol)

		upArgs := make([]interface{}, 0, len(chunk)*2)
		downArgs := make([]interface{}, 0, len(chunk)*2)
		inPlaceholders := make([]string, len(chunk))
		inArgs := make([]interface{}, len(chunk))

		for i, item := range chunk {
			upCase.WriteString(" WHEN ? THEN ?")
			downCase.WriteString(" WHEN ? THEN ?")
			upArgs = append(upArgs, item.key, item.up)
			downArgs = append(downArgs, item.key, item.down)
			inPlaceholders[i] = "?"
			inArgs[i] = item.key
		}
		upCase.WriteString(" ELSE 0 END")
		downCase.WriteString(" ELSE 0 END")

		var query strings.Builder
		query.WriteString("UPDATE ")
		query.WriteString(table)
		query.WriteString(" SET up_bytes = ")
		query.WriteString(upCase.String())
		query.WriteString(", down_bytes = ")
		query.WriteString(downCase.String())
		query.WriteString(", updated_at = ? WHERE ")
		if extraWhere != "" {
			query.WriteString(extraWhere)
			query.WriteString(" AND ")
		}
		query.WriteString(keyCol)
		query.WriteString(" IN (")
		query.WriteString(strings.Join(inPlaceholders, ","))
		query.WriteString(")")

		args := make([]interface{}, 0, len(upArgs)+len(downArgs)+1+len(extraArgs)+len(inArgs))
		args = append(args, upArgs...)
		args = append(args, downArgs...)
		args = append(args, now)
		args = append(args, extraArgs...)
		args = append(args, inArgs...)

		if err := tx.Exec(query.String(), args...).Error; err != nil {
			return err
		}
	}
	return nil
}

func findUsersByEmailsChunked(tx *gorm.DB, emails []string, selectCols ...string) ([]domain.User, error) {
	if len(emails) == 0 {
		return nil, nil
	}
	result := make([]domain.User, 0, len(emails))
	for start := 0; start < len(emails); start += trafficUpdateBatchSize {
		end := start + trafficUpdateBatchSize
		if end > len(emails) {
			end = len(emails)
		}
		q := tx
		if len(selectCols) > 0 {
			q = q.Select(selectCols)
		}
		var chunk []domain.User
		if err := q.Where("email IN ?", emails[start:end]).Find(&chunk).Error; err != nil {
			return nil, err
		}
		result = append(result, chunk...)
	}
	return result, nil
}

type userInboundTagPatch struct {
	id          uint
	inboundTags string
	inboundTag  string
}

// batchUpdateUserInboundTags updates inbound_tags and inbound_tag in chunks without touching traffic counters.
func batchUpdateUserInboundTags(tx *gorm.DB, patches []userInboundTagPatch) error {
	for start := 0; start < len(patches); start += trafficUpdateBatchSize {
		end := start + trafficUpdateBatchSize
		if end > len(patches) {
			end = len(patches)
		}
		chunk := patches[start:end]

		var tagsCase, legacyCase strings.Builder
		tagsCase.WriteString("CASE id")
		legacyCase.WriteString("CASE id")

		tagsArgs := make([]interface{}, 0, len(chunk)*2)
		legacyArgs := make([]interface{}, 0, len(chunk)*2)
		inPlaceholders := make([]string, len(chunk))
		inArgs := make([]interface{}, len(chunk))

		for i, p := range chunk {
			tagsCase.WriteString(" WHEN ? THEN ?")
			legacyCase.WriteString(" WHEN ? THEN ?")
			tagsArgs = append(tagsArgs, p.id, p.inboundTags)
			legacyArgs = append(legacyArgs, p.id, p.inboundTag)
			inPlaceholders[i] = "?"
			inArgs[i] = p.id
		}
		tagsCase.WriteString(" ELSE inbound_tags END")
		legacyCase.WriteString(" ELSE inbound_tag END")

		var query strings.Builder
		query.WriteString("UPDATE users SET inbound_tags = ")
		query.WriteString(tagsCase.String())
		query.WriteString(", inbound_tag = ")
		query.WriteString(legacyCase.String())
		query.WriteString(" WHERE id IN (")
		query.WriteString(strings.Join(inPlaceholders, ","))
		query.WriteString(")")

		args := make([]interface{}, 0, len(tagsArgs)+len(legacyArgs)+len(inArgs))
		args = append(args, tagsArgs...)
		args = append(args, legacyArgs...)
		args = append(args, inArgs...)

		if err := tx.Exec(query.String(), args...).Error; err != nil {
			return err
		}
	}
	return nil
}
