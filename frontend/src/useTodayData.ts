import {useEffect, useMemo, useState} from 'react';
import {useCachedQuery} from './useCachedQuery';
import {api} from '../api';
import {buildTodayModel, moscowDate} from './today-model';
import type {ApiCourse, ApiDashboard, ApiGrade, ApiLesson} from './today-model';

type TodaySnapshot = ApiDashboard & {
  lessons: ApiLesson[];
  courses: ApiCourse[];
  grades: ApiGrade[];
  groupNumber: number | null;
  hasUnread: boolean;
};

export function loadTodayData(date = moscowDate()) {
  return api<TodaySnapshot>(`/dashboard/today?date=${date}`);
}

export function useTodayData() {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const update = () => setNow(new Date());
    const timer = window.setInterval(update, 60000);
    document.addEventListener('visibilitychange', update);
    return () => {window.clearInterval(timer); document.removeEventListener('visibilitychange', update);};
  }, []);
  const date = moscowDate(now);
  const query = useCachedQuery('today:' + date, () => loadTodayData(date));
  const snapshot = query.data;
  const data = useMemo(() => snapshot ? buildTodayModel({
    ...snapshot,
    nextLessons: [...snapshot.lessons, ...snapshot.nextLessons],
    deadlines: snapshot.deadlines.filter(item => !item.deadlineEndAt || Date.parse(item.deadlineEndAt) >= now.getTime()),
  }, snapshot.lessons, snapshot.courses, snapshot.grades, now,
  snapshot.groupNumber === null ? undefined : {student: {group: {groupNumber: snapshot.groupNumber}}},
  snapshot.hasUnread ? [{notificationReadAt: null}] : []) : null, [snapshot, now]);
  return {...query, data};
}
