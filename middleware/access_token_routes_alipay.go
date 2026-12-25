package middleware

func init() {
	accessTokenRouteRules["POST /api/user/alipay/amount"] = accessTokenScopeRule("wallet:read")
	accessTokenRouteRules["POST /api/user/alipay/pay"] = accessTokenScopeRule("wallet:write")
	accessTokenRouteRules["POST /api/subscription/alipay/pay"] = accessTokenScopeRule("wallet:write")
}
