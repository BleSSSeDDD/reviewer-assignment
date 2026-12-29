import http from 'k6/http';
import { check, fail } from 'k6';
import { Trend } from 'k6/metrics';

const base = __ENV.BASE_URL || 'http://localhost:8080';
const headers = { 'Content-Type': 'application/json' };
const create = new Trend('create_pr', true);
const reassign = new Trend('reassign_pr', true);

export const options = {
  vus: 10,
  iterations: 1000,
  thresholds: { checks: ['rate==1'], http_req_failed: ['rate==0'] },
};

// Reuse one team so the measured requests only create and reassign PRs.
export function setup() {
  const team = 'pool_' + Date.now();
  const members = Array.from({ length: 5000 }, (_, i) => ({
    user_id: team + '_' + i, username: 'User ' + i, is_active: i % 5 !== 4,
  }));
  const r = http.post(base + '/team/add', JSON.stringify({ team_name: team, members }), { headers });
  if (r.status !== 201) fail('team creation failed: ' + r.status);
  return team;
}

export default function(team) {
  const id = `${team}_${__VU}_${__ITER}`;
  function eligible(user) {
    const n = Number(user.slice(team.length + 1));
    return user.startsWith(team + '_') && Number.isInteger(n) && n > 0 && n < 5000 && n % 5 !== 4;
  }
  let r = http.post(base + '/pullRequest/create', JSON.stringify({
    pull_request_id: id, pull_request_name: 'Load test', author_id: team + '_0',
  }), { headers });
  create.add(r.timings.duration);
  const ids = r.status === 201 && r.json('pr.assigned_reviewers');
  if (!check(ids, { 'two active reviewers': v => v && v.length === 2 && v[0] !== v[1] && v.every(eligible) })) return;

  r = http.post(base + '/pullRequest/reassign', JSON.stringify({
    pull_request_id: id, old_user_id: ids[0],
  }), { headers });
  reassign.add(r.timings.duration);
  const replacement = r.status === 200 && r.json('replaced_by');
  check(replacement, { 'new active reviewer': v => v && eligible(v) && !ids.includes(v) });
}
