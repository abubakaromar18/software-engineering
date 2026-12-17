package dev.omar.isolation.experiment;

/** What a script measured: the verdict and the facts it rests on. */
public record Observation(Verdict verdict, String evidence) {

    public static Observation of(boolean anomalyHappened, String evidence) {
        return new Observation(anomalyHappened ? Verdict.ANOMALY : Verdict.PREVENTED, evidence);
    }
}
