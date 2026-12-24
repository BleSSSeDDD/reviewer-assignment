import http from 'k6/http';
import { check } from 'k6';
import { Trend } from 'k6/metrics';

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const headers = { 'Content-Type': 'application/json' };
const create = new Trend('create_pr', true);
const reassign = new Trend('reassign_pr', true);
const merge = new Trend('merge_pr', true);
const reviews = new Trend('get_review', true);

export const options = {
  vus: Number(__ENV.VUS || 10),
  duration: __ENV.DURATION || '30s',
  summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    checks: ['rate==1'],
    http_req_failed: ['rate==0'],
  },
};

function post(path, body, metric) {
  const res = http.post(BASE_URL + path, JSON.stringify(body), { headers });
  if (metric) metric.add(res.timings.duration);
  return res;
}

export default function() {
  const id = `load_${Date.now()}_${__VU}_${__ITER}`;
  const users = ['author', 'a', 'b', 'c'].map((name) => `${name}_${id}`);
  const team = {
    team_name: id,
    members: users.map((user_id) => ({ user_id, username: user_id, is_active: true })),
  };
  let res = post('/team/add', team);
  if (!check(res, { 'команда создана': (r) => r.status === 201 })) return;

  res = http.get(`${BASE_URL}/team/get?team_name=${id}`, { tags: { name: 'GET /team/get' } });
  check(res, { 'в команде четыре человека': (r) => r.status === 200 && r.json('members').length === 4 });

  const pr = { pull_request_id: id };
  res = post('/pullRequest/create', { ...pr, pull_request_name: 'Load test', author_id: users[0] }, create);
  if (!check(res, { 'PR создан': (r) => r.status === 201 })) return;
  const ids = res.json('pr.assigned_reviewers');
  if (!check(ids, {
    'назначены два ревьюера': (v) => Array.isArray(v) && v.length === 2 &&
      v[0] !== v[1] && v.every((user) => users.slice(1).includes(user)),
  })) return;

  const replacement = users.slice(1).find((user) => !ids.includes(user));
  res = post('/pullRequest/reassign', { ...pr, old_user_id: ids[0] }, reassign);
  check(res, { 'замена ревьюера': (r) => r.status === 200 && r.json('replaced_by') === replacement });

  res = http.get(`${BASE_URL}/users/getReview?user_id=${replacement}`, { tags: { name: 'GET /users/getReview' } });
  reviews.add(res.timings.duration);
  check(res, { 'PR виден новому ревьюеру': (r) =>
    r.status === 200 && r.json('pull_requests.0.pull_request_id') === id,
  });

  res = post('/users/setIsActive', { user_id: ids[0], is_active: false });
  check(res, { 'смена статуса': (r) => r.status === 200 && r.json('user.is_active') === false });

  res = post('/pullRequest/merge', pr, merge);
  check(res, { 'PR слит': (r) => r.status === 200 && r.json('pr.status') === 'MERGED' });
}
