# Public GeoIP and ASN lookup

NaiveProxy enriches active-client details through the public `ipwho.is` HTTPS API. No local GeoIP database, MaxMind account, License Key, or scheduled database update is required.

## Returned fields

For a public client IP, the API can return country, region, city, ASN and network organization/ISP. City-level location is an estimate based on the IP network, not the physical location of a device. Private, loopback, link-local, invalid and non-routable addresses are not sent to the API.

## Privacy and availability

The proxy sends the client's public IP address to `https://ipwho.is`. The provider can therefore observe the lookup IP and request time. If external IP disclosure is not acceptable, disable this feature in a future configurable setting or use a self-hosted database/provider.

The implementation caches successful results for 24 hours and failed lookups for 10 minutes, with a bounded in-memory cache. Each first lookup has a 2-second timeout. If the provider is unavailable, rate-limits the server, or returns no result, proxy connections continue normally and GeoIP fields remain empty.

The public no-key endpoint documents a limit of 1,000 requests per day and is for non-commercial use. Check the provider's current terms and limits before using it for commercial or high-volume traffic. No API key or registration is needed for the public endpoint.

## Provider references

- API documentation: https://ipwhois.io/documentation
- Provider terms and limits are subject to change.
