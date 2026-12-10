# Amina orders an electric kettle and two packets of tea, and it gets paid.
source "$(dirname "${BASH_SOURCE[0]}")/amina.sh"
P=$(curl -s "$GW/api/products?size=20")
KETTLE=$(echo "$P" | jq -r '.content[]|select(.sku=="KTL-ELEC-17")|.id')
TEA=$(echo "$P" | jq -r '.content[]|select(.sku=="TEA-KTDA-1KG")|.id')
ORDER=$(curl -s $GW/api/orders -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"items\":[{\"productId\":\"$KETTLE\",\"quantity\":1},{\"productId\":\"$TEA\",\"quantity\":2}]}" | jq -r .id)
export ORDER
for _ in $(seq 1 40); do
  [ "$(curl -s $GW/api/orders/$ORDER -H "Authorization: Bearer $TOKEN" | jq -r .status)" = PAID ] && break
  sleep 0.5
done
