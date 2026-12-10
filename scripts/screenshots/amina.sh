# Signs Amina in once and reuses her token, so the shots don't trip the login rate limit.
GW=http://localhost:8080
if [ -s /tmp/amina.token ]; then
  TOKEN=$(cat /tmp/amina.token)
else
  curl -s $GW/api/auth/register -H 'Content-Type: application/json' \
    -d '{"email":"amina.wanjiru@example.co.ke","password":"Nyama-choma-2026","fullName":"Amina Wanjiru"}' >/dev/null
  TOKEN=$(curl -s $GW/api/auth/login -H 'Content-Type: application/json' \
    -d '{"email":"amina.wanjiru@example.co.ke","password":"Nyama-choma-2026"}' | jq -r .accessToken)
  echo "$TOKEN" > /tmp/amina.token
fi
export TOKEN
