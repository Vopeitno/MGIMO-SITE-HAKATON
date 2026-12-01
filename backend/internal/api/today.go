package api

import (
	"encoding/json"
	"net/http"
)

func (s *Server) resourceToday(w http.ResponseWriter, r *http.Request, p *Principal) {
	from, _, err := academicDates(r.URL.Query(), false)
	if err != nil {
		fail(w, 400, "BAD_REQUEST", "Некорректная дата")
		return
	}

	// Use a single database snapshot and restrict every section to the current student.
	var snapshot json.RawMessage
	err = s.DB.QueryRow(r.Context(), `
WITH own_courses AS (
 SELECT c."courseID", c.title FROM courses c
 WHERE EXISTS (SELECT 1 FROM student_course_access a WHERE a."studentID"=NULLIF($2,'')::uuid AND a."courseID"=c."courseID")
), day_lessons AS (
 SELECT l.* FROM lessons l WHERE l."startAt">=$3 AND l."startAt"<$4
 AND EXISTS (SELECT 1 FROM student_lesson_access a WHERE a."studentID"=NULLIF($2,'')::uuid AND a."lessonID"=l."lessonID")
), next_lessons AS (
 SELECT l.* FROM lessons l WHERE l."startAt">=$4 AND l."lessonStatus"<>'canceled'
 AND EXISTS (SELECT 1 FROM student_lesson_access a WHERE a."studentID"=NULLIF($2,'')::uuid AND a."lessonID"=l."lessonID")
 ORDER BY l."startAt",l."lessonID" LIMIT 1
), recent_appointments AS (
 SELECT "appoinmentID","appointmentTitle","appointmentStatus",created_at FROM appointment WHERE "studentID"=NULLIF($2,'')::uuid
 ORDER BY created_at DESC,"appoinmentID" LIMIT 20
), upcoming_deadlines AS (
 SELECT d."deadlineID",d."courseID",d."deadlineTitle",d."deadlineEndAt" FROM deadlines d JOIN own_courses c USING ("courseID")
 WHERE d."deadlineEndAt" IS NULL OR d."deadlineEndAt">=now()
 ORDER BY d."deadlineEndAt" NULLS LAST,d."deadlineID" LIMIT 20
)
SELECT jsonb_build_object(
 'user',jsonb_build_object('accountID',$1::text),
 'groupNumber',(SELECT g."groupNumber" FROM students st JOIN groups g USING ("groupID") WHERE st."studentID"=NULLIF($2,'')::uuid),
 'hasUnread',EXISTS(SELECT 1 FROM notifications r WHERE r."studentID"=NULLIF($2,'')::uuid AND r."notificationReadAt" IS NULL`+studentNotificationVisibility+`),
 'lessons',(SELECT COALESCE(jsonb_agg(`+academicLessonJSON+` ORDER BY l."startAt",l."lessonID"),'[]'::jsonb) FROM day_lessons l),
 'nextLessons',(SELECT COALESCE(jsonb_agg(`+academicLessonJSON+`),'[]'::jsonb) FROM next_lessons l),
 'courses',(SELECT COALESCE(jsonb_agg(c ORDER BY c."courseID"),'[]'::jsonb) FROM own_courses c),
 'grades',(SELECT COALESCE(jsonb_agg(jsonb_build_object('courseID',g."courseID",'score',g.score,'credit',g.credit) ORDER BY g."courseID"),'[]'::jsonb)
   FROM effective_course_scores g JOIN own_courses c USING ("courseID") WHERE g."studentID"=NULLIF($2,'')::uuid),
 'appointments',(SELECT COALESCE(jsonb_agg(a ORDER BY a.created_at DESC,a."appoinmentID"),'[]'::jsonb) FROM recent_appointments a),
 'deadlines',(SELECT COALESCE(jsonb_agg(d ORDER BY d."deadlineEndAt" NULLS LAST,d."deadlineID"),'[]'::jsonb) FROM upcoming_deadlines d)
)`, p.AccountID, p.StudentID, from, from.AddDate(0, 0, 1)).Scan(&snapshot)
	if err != nil {
		resourceError(w, err)
		return
	}
	write(w, http.StatusOK, snapshot)
}
