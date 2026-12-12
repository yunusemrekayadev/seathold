INSERT INTO showing (id, starts_at, auditorium)
VALUES
    ('friday', '2026-12-18 20:30+03', '01'),
    ('saturday', '2026-12-19 18:30+03', '01')
ON CONFLICT (id) DO NOTHING;

INSERT INTO showing_seat (showing_id, id, row_label, number, price_minor, reserved, accessible)
SELECT showing.id, label.row_label || number, label.row_label, number,
       CASE WHEN label.row_label IN ('D', 'E', 'F') THEN 34000 ELSE 27000 END,
       CASE WHEN showing.id = 'friday' THEN
           label.row_label || number IN ('A2','A3','B5','B6','C6','C7','C8','D4','D5','D9','E6','E7','F6','F7','G10')
       ELSE
           label.row_label || number IN ('A5','A6','B3','B4','C7','C8','D5','E10','E11','F7','G2','G3')
       END,
       label.row_label = 'G' AND number IN (1, 12)
FROM showing
CROSS JOIN (VALUES ('A'),('B'),('C'),('D'),('E'),('F'),('G')) AS label(row_label)
CROSS JOIN generate_series(1, 12) AS number
WHERE showing.id IN ('friday', 'saturday')
ON CONFLICT (showing_id, id) DO NOTHING;
