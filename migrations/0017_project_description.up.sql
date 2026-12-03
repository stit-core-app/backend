-- 0016_project_description: описание проекта — строка, которую агент передаёт при подключении; NULL — описания нет.
ALTER TABLE projects ADD COLUMN description TEXT;
