import http from 'k6/http';
import { check } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://host.docker.internal:8080';

export const options = {
  vus: 1,
  iterations: 1,
  thresholds: { checks: ['rate==1'], http_req_failed: ['rate==0'] },
};

function isEmptyList(value) {
  return Array.isArray(value) && value.length === 0;
}

function checkReassign(timestamp, headers) {
  const author = `lead_${timestamp}`;
  const candidates = ['a', 'b', 'c'].map((id) => `${id}_${timestamp}`);
  const team = {
    team_name: `review_${timestamp}`,
    members: [author, ...candidates].map((id) => ({ user_id: id, username: id, is_active: true })),
  };
  const created = http.post(`${BASE_URL}/team/add`, JSON.stringify(team), { headers });
  if (!check(created, { 'команда для замены ревьюера': (r) => r.status === 201 })) return;

  const id = `review_pr_${timestamp}`;
  const pr = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify({
    pull_request_id: id, pull_request_name: 'Review', author_id: author,
  }), { headers });
  const reviewers = pr.json('pr.assigned_reviewers');
  if (!check(reviewers, {
    'назначены два разных ревьюера из команды': (ids) => pr.status === 201 &&
      Array.isArray(ids) && ids.length === 2 && ids[0] !== ids[1] && ids.every((v) => candidates.includes(v)),
  })) return;

  const replacement = candidates.find((v) => !reviewers.includes(v));
  const request = ['POST', `${BASE_URL}/pullRequest/reassign`, JSON.stringify({
    pull_request_id: id, old_user_id: reviewers[0],
  }), { headers, responseCallback: http.expectedStatuses(200, 409) }];

  const results = http.batch([request, request]);
  check(results, {
    'один запрос заменил ревьюера, второй получил NOT_ASSIGNED': (rs) =>
      rs.some((r) => r.status === 200 && r.json('replaced_by') === replacement) &&
      rs.some((r) => r.status === 409 && r.json('error.code') === 'NOT_ASSIGNED'),
  });

  const merged = http.post(`${BASE_URL}/pullRequest/merge`, JSON.stringify({ pull_request_id: id }), { headers });
  check(merged.json('pr.assigned_reviewers'), {
    'сохранились новый и второй ревьюеры': (ids) =>
      Array.isArray(ids) && ids.length === 2 && ids.includes(replacement) && ids.includes(reviewers[1]),
  });
}

export default function() {
  const headers = { 'Content-Type': 'application/json' };
  const conflict = { headers, responseCallback: http.expectedStatuses(409) };
  const notFound = { headers, responseCallback: http.expectedStatuses(404) };
  const timestamp = `${Date.now()}_${__VU}_${__ITER}`;
  const author = `e2e_author_${timestamp}`;
  const reviewer = `e2e_reviewer_${timestamp}`;
  
  const teamPayload = {
    team_name: `e2e_team_${timestamp}`,
    members: [
      { user_id: author, username: 'E2E_User1', is_active: true },
      { user_id: reviewer, username: 'E2E_User2', is_active: true },
      { user_id: `inactive_${timestamp}`, username: 'Inactive', is_active: false },
    ],
  };
  
  const duplicate = http.post(`${BASE_URL}/team/add`, JSON.stringify({
    ...teamPayload,
    members: [...teamPayload.members, { ...teamPayload.members[0], is_active: false }],
  }), { headers, responseCallback: http.expectedStatuses(400) });
  check(duplicate, {
    'повторный user_id отклонён до создания команды': (r) =>
      r.status === 400 && r.json('error.code') === 'DUPLICATE_MEMBER',
  });

  let res = http.post(`${BASE_URL}/team/add`, JSON.stringify(teamPayload), { headers });
  check(res, { 'создание команды': (r) => r.status === 201 });
  
  res = http.get(`${BASE_URL}/team/get?team_name=${teamPayload.team_name}`);
  check(res, { 'получение команды': (r) => r.status === 200 });

  const transfer = {
    team_name: `transfer_${timestamp}`,
    members: [
      { user_id: reviewer, username: 'Alice, "QA"', is_active: false },
      { user_id: `extra_${timestamp}`, username: 'x'.repeat(101), is_active: true },
    ],
  };
  res = http.post(`${BASE_URL}/team/add`, JSON.stringify(transfer), {
    headers, responseCallback: http.expectedStatuses(400),
  });
  check(res, { 'ошибка в конце списка участников': (r) =>
    r.status === 400 && r.json('error.code') === 'VALUE_TOO_LONG',
  });
  res = http.get(`${BASE_URL}/team/get?team_name=${teamPayload.team_name}`);
  check(res, { 'неудачный перенос сохранил исходного участника': (r) =>
    r.status === 200 && r.json('members').some((m) =>
      m.user_id === reviewer && m.username === 'E2E_User2' && m.is_active),
  });
  
  const emptyTeam = { team_name: `empty_${timestamp}`, members: [] };
  res = http.post(`${BASE_URL}/team/add`, JSON.stringify(emptyTeam), { headers });
  check(res, { 'создание пустой команды': (r) => r.status === 201 });
  res = http.get(`${BASE_URL}/team/get?team_name=${emptyTeam.team_name}`);
  check(res, { 'пустой список участников': (r) => r.status === 200 && isEmptyList(r.json('members')) });

  const prPayload = {
    pull_request_id: `e2e_pr_${timestamp}`,
    pull_request_name: 'E2E Test Feature',
    author_id: author,
  };
  
  res = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify(prPayload), { headers });
  if (!check(res, { 'создание pr': (r) => r.status === 201 })) return;

  const assigned = res.json('pr.assigned_reviewers');
  check(assigned, {
    'назначен единственный доступный ревьюер': (ids) =>
      Array.isArray(ids) && ids.length === 1 && ids[0] === reviewer,
  });

  res = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify(prPayload), conflict);
  check(res, { 'дубликат pr': (r) => r.status === 409 && r.json('error.code') === 'PR_EXISTS' });

  res = http.post(`${BASE_URL}/team/add`, JSON.stringify({
    team_name: 'x'.repeat(101), members: [],
  }), { headers, responseCallback: http.expectedStatuses(400) });
  check(res, { 'длинное название команды': (r) => r.status === 400 && r.json('error.code') === 'VALUE_TOO_LONG' });

  res = http.get(`${BASE_URL}/users/getReview?user_id=${reviewer}`);
  check(res, {
    'ревьюер видит созданный pr': (r) => r.status === 200 &&
      r.json('pull_requests')?.some((pr) => pr.pull_request_id === prPayload.pull_request_id),
  });

  const firstId = `a_${timestamp}`;
  res = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify({
    ...prPayload, pull_request_id: firstId,
  }), { headers });
  check(res, { 'второй PR создан': (r) => r.status === 201 });

  const history = `${BASE_URL}/users/getReview?user_id=${reviewer}`;
  const page = (params) => http.get(history + params).json('pull_requests').map((pr) => pr.pull_request_id);
  const all = page('');
  check(all, {
    'без limit возвращаются все PR в порядке ID': (ids) =>
      ids.length === 2 && ids[0] === firstId && ids[1] === prPayload.pull_request_id,
  });
  check(page('&limit=1'), {
    'первая страница': (ids) => ids.length === 1 && ids[0] === firstId,
  });
  check(page('&limit=1&offset=1'), {
    'вторая страница': (ids) => ids.length === 1 && ids[0] === prPayload.pull_request_id,
  });
  check(page('&limit=100&offset=2'), { 'за последней страницей пустой список': isEmptyList });

  res = http.get(`${BASE_URL}/users/getReview?user_id=${author}`);
  check(res, {
    'у автора пустой список ревью': (r) => r.status === 200 &&
      isEmptyList(r.json('pull_requests')),
  });

  res = http.post(`${BASE_URL}/pullRequest/reassign`, JSON.stringify({
    pull_request_id: prPayload.pull_request_id,
    old_user_id: reviewer
  }), conflict);
  check(res, {
    'некем заменить ревьюера': (r) => r.status === 409 && r.json('error.code') === 'NO_CANDIDATE',
  });

  res = http.post(`${BASE_URL}/users/setIsActive`, JSON.stringify({
    user_id: reviewer,
    is_active: false
  }), { headers });
  check(res, { 'смена статуса сохраняет команду': (r) =>
    r.status === 200 && r.json('user.is_active') === false && r.json('user.team_name') === teamPayload.team_name,
  });
  res = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify({
    ...prPayload, pull_request_id: `no_reviewer_${timestamp}`,
  }), { headers });
  check(res, { 'неактивные участники и автор не назначены': (r) =>
    r.status === 201 && isEmptyList(r.json('pr.assigned_reviewers')),
  });
  checkReassign(timestamp, headers);
  
  const merge = ['POST', `${BASE_URL}/pullRequest/merge`, JSON.stringify({
    pull_request_id: prPayload.pull_request_id
  }), { headers }];
  const merges = http.batch([merge, merge]);
  check(merges, {
    'оба запроса вернули merged': (rs) => rs.every((r) => r.status === 200 && r.json('pr.status') === 'MERGED'),
    'повторный merge не меняет время': ([a, b]) =>
      !!a.json('pr.mergedAt') && a.json('pr.mergedAt') === b.json('pr.mergedAt'),
  });

  const soloId = `e2e_solo_${timestamp}`;
  res = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify({
    ...prPayload, pull_request_id: soloId
  }), { headers });
  check(res, {
    'неактивный ревьюер не назначен': (r) => r.status === 201 &&
      isEmptyList(r.json('pr.assigned_reviewers')),
  });

  res = http.post(`${BASE_URL}/pullRequest/merge`, JSON.stringify({
    pull_request_id: soloId
  }), { headers });
  check(res, {
    'после merge список ревьюеров пуст': (r) => r.status === 200 &&
      isEmptyList(r.json('pr.assigned_reviewers')),
  });
  
  res = http.post(`${BASE_URL}/team/add`, JSON.stringify(teamPayload), conflict);
  check(res, { 'ошибка дублирования команды': (r) => r.status === 409 });

  transfer.members[1].username = 'Иван';
  res = http.post(`${BASE_URL}/team/add`, JSON.stringify(transfer), { headers });
  check(res, { 'повторный перенос после исправления': (r) => r.status === 201 });
  res = http.get(`${BASE_URL}/team/get?team_name=${transfer.team_name}`);
  check(res, { 'новые и обновлённые участники сохранили свои имена и статусы': (r) =>
    r.status === 200 && r.json('members').length === 2 && transfer.members.every((want) =>
      r.json('members').some((m) => m.user_id === want.user_id &&
        m.username === want.username && m.is_active === want.is_active)),
  });
  
  res = http.get(`${BASE_URL}/team/get?team_name=nonexistent_team`, notFound);
  check(res, { 'ошибка несуществующей команды': (r) => r.status === 404 });
  
  res = http.post(`${BASE_URL}/pullRequest/create`, JSON.stringify({
    pull_request_id: `e2e_pr_invalid_${timestamp}`,
    pull_request_name: 'Invalid PR',
    author_id: 'non_existent_user',
  }), notFound);
  check(res, { 'ошибка несуществующего автора': (r) => r.status === 404 });
  
  res = http.post(`${BASE_URL}/pullRequest/reassign`, JSON.stringify({
    pull_request_id: prPayload.pull_request_id,
    old_user_id: reviewer
  }), conflict);
  check(res, { 'ошибка переназначения на merged pr': (r) => r.status === 409 && r.json('error.code') === 'PR_MERGED' });
}
