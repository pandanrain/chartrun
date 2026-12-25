SELECT
  COALESCE(o.dt, a.dt) AS dt,
  COALESCE(o.channel, CASE a.channel
    WHEN 'tiktok_ads' THEN 'tiktok'
    WHEN 'fb_ads' THEN 'meta'
    ELSE a.channel
  END) AS channel,
  o.gmv,
  o.orders,
  a.spend_usd,
  a.clicks
FROM orders o
FULL OUTER JOIN ad_spend a
  ON CAST(o.dt AS DATE) = CAST(a.dt AS DATE)
  AND o.channel = CASE a.channel
    WHEN 'tiktok_ads' THEN 'tiktok'
    WHEN 'fb_ads' THEN 'meta'
    ELSE a.channel
  END
