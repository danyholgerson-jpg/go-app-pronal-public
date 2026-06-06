-- Sudo admin role
INSERT INTO roles (name, description) VALUES ('sudo_admin', 'Sudo admin with access to sudo_admin_dashboard');
INSERT INTO user_roles (user_id, role_id) VALUES (2, (SELECT id FROM roles WHERE name='sudo_admin'));
