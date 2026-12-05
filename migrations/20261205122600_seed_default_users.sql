-- +goose Up
INSERT INTO users (username, password_hash) VALUES
    -- frodo: "ofTheNineFingers"
    ('frodo', '$2a$10$B6O/n6teuCzpuh66jrUAdeaJ3WvXcxRkzpN0x7H.di9G9e/NGb9Me'),
    -- samwise: "theStrong"
    ('samwise', '$2a$10$EWZpvYhUJtJcEMmm/IBOsOGIcpxUnGIVMRiDlN/nxl1RRwWGkJtty'),
    -- saruman: intentionally invalid hash format for error/stack-trace observability testing
    ('saruman', 'invalidFormat')
ON CONFLICT (username) DO NOTHING;

-- +goose Down
DELETE FROM users WHERE username IN ('frodo', 'samwise', 'saruman');
