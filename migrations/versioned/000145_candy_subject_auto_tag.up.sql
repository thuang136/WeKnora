-- Upgrade the disabled automatic-tagging defaults created for selected Candy subjects.
UPDATE knowledge_bases
SET auto_tag_config = jsonb_set(auto_tag_config, '{enabled}', 'true'::jsonb)
WHERE deleted_at IS NULL
  AND auto_tag_config @> '{"enabled": false, "school_subjects_only": true, "max_tags": 1}'::jsonb
  AND EXISTS (
      SELECT 1 FROM candy_provisionings AS binding
      WHERE binding.knowledge_base_id = knowledge_bases.id
        AND binding.tenant_id = knowledge_bases.tenant_id
  );
