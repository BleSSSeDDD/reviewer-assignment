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
    ],
  };
  
  let res = http.post(`${BASE_URL}/team/add`, JSON.stringify(teamPayload), { headers });
  check(res, { 'создание команды': (r) => r.status === 201 });
  
  res = http.get(`${BASE_URL}/team/get?team_name=${teamPayload.team_name}`);
  check(res, { 'получение команды': (r) => r.status === 200 });
  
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

  res = http.get(`${BASE_URL}/users/getReview?user_id=${reviewer}`);
  check(res, {
    'ревьюер видит созданный pr': (r) => r.status === 200 &&
      r.json('pull_requests')?.some((pr) => pr.pull_request_id === prPayload.pull_request_id),
  });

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
  check(res, { 'обновление статуса пользователя': (r) => r.status === 200 });
  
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