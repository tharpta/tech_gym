package models

import (
	"time"

	"github.com/tylertharp/tech_gym/config"
)

type WaitlistEntry struct {
	ID        int
	UserID    int
	GymID     int
	Position  int
	JoinedAt  time.Time
	Notified  bool
}

// AddToWaitlist adds a user to a gym's waitlist
func AddToWaitlist(userID, gymID int) (*WaitlistEntry, error) {
	// Get the next position number
	var nextPosition int
	err := config.DB.QueryRow(`
		SELECT COALESCE(MAX(position), 0) + 1
		FROM waitlist
		WHERE gym_id = $1`,
		gymID).Scan(&nextPosition)
	if err != nil {
		return nil, err
	}

	var entry WaitlistEntry
	err = config.DB.QueryRow(`
		INSERT INTO waitlist (user_id, gym_id, position)
		VALUES ($1, $2, $3)
		RETURNING id, user_id, gym_id, position, joined_at, notified`,
		userID, gymID, nextPosition).Scan(
		&entry.ID, &entry.UserID, &entry.GymID,
		&entry.Position, &entry.JoinedAt, &entry.Notified)
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// GetWaitlistPosition returns a user's position in a gym's waitlist
func GetWaitlistPosition(userID, gymID int) (int, error) {
	var position int
	err := config.DB.QueryRow(`
		SELECT position
		FROM waitlist
		WHERE user_id = $1 AND gym_id = $2`,
		userID, gymID).Scan(&position)
	if err != nil {
		return 0, err
	}
	return position, nil
}

// GetNextInLine returns the next unnotified person in line for a gym
func GetNextInLine(gymID int) (*WaitlistEntry, error) {
	var entry WaitlistEntry
	err := config.DB.QueryRow(`
		SELECT id, user_id, gym_id, position, joined_at, notified
		FROM waitlist
		WHERE gym_id = $1 AND notified = false
		ORDER BY position ASC
		LIMIT 1`,
		gymID).Scan(
		&entry.ID, &entry.UserID, &entry.GymID,
		&entry.Position, &entry.JoinedAt, &entry.Notified)
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// MarkAsNotified marks a waitlist entry as notified
func (w *WaitlistEntry) MarkAsNotified() error {
	_, err := config.DB.Exec(`
		UPDATE waitlist
		SET notified = true
		WHERE id = $1`,
		w.ID)
	if err != nil {
		return err
	}
	w.Notified = true
	return nil
}

// RemoveFromWaitlist removes a user from a gym's waitlist
func RemoveFromWaitlist(userID, gymID int) error {
	_, err := config.DB.Exec(`
		DELETE FROM waitlist
		WHERE user_id = $1 AND gym_id = $2`,
		userID, gymID)
	return err
}

// ReorderWaitlist reorders the waitlist after someone is removed
func ReorderWaitlist(gymID int) error {
	_, err := config.DB.Exec(`
		WITH ranked AS (
			SELECT id, ROW_NUMBER() OVER (ORDER BY position) as new_position
			FROM waitlist
			WHERE gym_id = $1
		)
		UPDATE waitlist w
		SET position = r.new_position
		FROM ranked r
		WHERE w.id = r.id`,
		gymID)
	return err
}
