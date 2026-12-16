-- A subsequent message in the project may have a different file open.
ALTER TABLE chat_schedules ADD COLUMN document_id TEXT NOT NULL DEFAULT '';
UPDATE chat_schedules SET document_id = (
    SELECT document_id FROM chat_threads WHERE chat_threads.id = chat_schedules.thread_id
);
