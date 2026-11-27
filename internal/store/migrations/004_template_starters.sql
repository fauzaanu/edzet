-- Add Markdown to the original, unedited built-in templates.
WITH starters(id, body) AS (
    VALUES
        ('a6a42eb3-f2f9-5608-82d5-3e9e92edd36a', '# މައުޟޫޢު

## ފޮނުވާ ފަރާތް

## ލިބޭ ފަރާތް

## ތާރީޚު

## ސިޓީގެ ބޮޑި

## ނިންމުން'),
        ('6ab4f961-78fb-55d9-a590-95fa475afe22', '# އަމިއްލަ ސިޓީ

## ސަލާމް

## ސިޓީގެ ބޮޑި

## ނިންމުން'),
        ('85715324-d3d1-5473-8f4f-2412b35ce60c', '# ވާހަކަ

## ފެށުން

## ޗެޕްޓަރ 1'),
        ('17ea1cce-471b-5ae5-b7c0-8e8cda1c1afa', '# މަޒުމޫނު

## ތަޢާރަފު

## މައި ބައި

## ނިންމުން'),
        ('e14a019e-aa3f-56c2-9a27-fe264609d171', '# ސުރުޚީ

## ތަޢާރަފު

## ތަފްޞީލު'),
        ('2ace441b-f8b7-5514-9fe2-00e2f6f3042e', '# ނޯޓު

## މުހިންމު ނުކުތާތައް

## ކުރަންޖެހޭ ކަންތައް')
)
UPDATE templates
SET content_json = json_set(content_json, '$.body', starters.body)
FROM starters
WHERE templates.id = starters.id
  AND templates.version = 1
  AND templates.deleted_at IS NULL
  AND json_extract(content_json, '$.body') = '';
