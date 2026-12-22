package com.neusoft.triage.profile;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import java.net.http.HttpClient;
import java.time.Duration;
import java.util.regex.Pattern;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.client.JdkClientHttpRequestFactory;
import org.springframework.stereotype.Component;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientException;

@Component
class WechatCodeExchange {
    private static final Pattern OPEN_ID = Pattern.compile("[A-Za-z0-9_-]{1,128}");
    private final String appId;
    private final String appSecret;
    private final ObjectMapper json;
    private final RestClient client;

    WechatCodeExchange(ObjectMapper json, @Value("${TRIAGE_WECHAT_APP_ID:}") String appId,
                       @Value("${TRIAGE_WECHAT_APP_SECRET:}") String appSecret) {
        this.json = json;
        this.appId = appId;
        this.appSecret = appSecret;
        var transport = HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(2))
                .followRedirects(HttpClient.Redirect.NEVER)
                .build();
        var requests = new JdkClientHttpRequestFactory(transport);
        requests.setReadTimeout(Duration.ofSeconds(4));
        this.client = RestClient.builder()
                .baseUrl("https://api.weixin.qq.com")
                .requestFactory(requests)
                .build();
    }

    boolean enabled() {
        return appId.matches("wx[A-Za-z0-9]{1,62}") && !appSecret.isBlank();
    }

    String appId() {
        return appId;
    }

    String exchange(String code) {
        if (!enabled()) {
            throw new ApiException(50301, "微信登录尚未配置，请使用患者账号登录");
        }
        if (code == null || code.isBlank() || code.length() > 256
                || code.codePoints().anyMatch(Character::isISOControl)) {
            throw new ApiException(40001, "微信授权码无效，请重新授权");
        }
        ProviderReply reply;
        try {
            String body = client.get().uri(builder -> builder.path("/sns/jscode2session")
                            .queryParam("appid", "{appId}")
                            .queryParam("secret", "{appSecret}")
                            .queryParam("js_code", "{code}")
                            .queryParam("grant_type", "authorization_code")
                            .build(appId, appSecret, code))
                    .retrieve().body(String.class);
            reply = body == null ? null : json.readValue(body, ProviderReply.class);
        } catch (JsonProcessingException | RestClientException error) {
            // Provider failures can contain the authorization exchange URI and its credentials.
            throw new ApiException(50301, "微信服务暂不可用，请稍后重试");
        }
        if (reply != null && (reply.errcode() == null || reply.errcode() == 0)
                && reply.openid() != null && OPEN_ID.matcher(reply.openid()).matches()) {
            return reply.openid();
        }
        if (reply != null && (Integer.valueOf(40029).equals(reply.errcode())
                || Integer.valueOf(40163).equals(reply.errcode()))) {
            throw new ApiException(40001, "微信授权码无效，请重新授权");
        }
        throw new ApiException(50301, "微信服务暂不可用，请稍后重试");
    }

    private record ProviderReply(String openid, Integer errcode) {}
}
